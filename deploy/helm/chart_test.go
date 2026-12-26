//go:build chart

// Tests of the Helm chart. They need helm and, with NOSQUARE_KUBECONFORM, kubeconform. Nothing contacts a cluster,
// and only the last command needs the network.
//
//	go test -tags chart ./deploy/helm
//	go test -tags chart ./deploy/helm -run ValuesTable -update
//	go test -tags chart ./deploy/helm -run SchemasAreComplete -update
package helm

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"
	"time"

	"go.yaml.in/yaml/v3"
)

var update = flag.Bool("update", false, "write the table of values into the README of the chart, and download the schemas")

const chart = "nosquare"

var sets = []string{"minimal", "ingress", "complete"}

type object = map[string]any

// render returns the manifests of one installation; the environment keeps helm away from any cluster.
func render(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("helm", append([]string{"template", "test", dir, "--namespace", "test"}, args...)...)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+os.DevNull)
	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problems
	if err := cmd.Run(); err != nil {
		return "", errors.New(problems.String())
	}
	return out.String(), nil
}

func objects(t *testing.T, args ...string) []object {
	t.Helper()
	text, err := render(t, chart, args...)
	if err != nil {
		t.Fatal(err)
	}
	var all []object
	decoder := yaml.NewDecoder(strings.NewReader(text))
	for {
		var o object
		if err := decoder.Decode(&o); errors.Is(err, io.EOF) {
			return all
		} else if err != nil {
			t.Fatal(err)
		}
		if o != nil {
			all = append(all, o)
		}
	}
}

// at walks into nested maps; nil if something on the way is missing.
func at(v any, path ...string) any {
	for _, key := range path {
		m, ok := v.(object)
		if !ok {
			return nil
		}
		v = m[key]
	}
	return v
}

func list(v any) []any { l, _ := v.([]any); return l }

func byKind(all []object, kind string) (found []object) {
	for _, o := range all {
		if o["kind"] == kind {
			found = append(found, o)
		}
	}
	return found
}

func values(name string) []string {
	return []string{"--values", filepath.Join("testdata", name+".yaml")}
}

// What the Pod Security standard "restricted" asks for, and what this chart promises beyond it.
func TestEveryPodIsHardened(t *testing.T) {
	for _, set := range sets {
		t.Run(set, func(t *testing.T) {
			all := objects(t, values(set)...)
			pods := 0
			for _, o := range all {
				switch o["kind"] {
				case "Secret", "Role", "RoleBinding", "ClusterRole", "ClusterRoleBinding":
					t.Errorf("the chart creates a %s", o["kind"])
				case "ServiceAccount":
					if o["automountServiceAccountToken"] != false {
						t.Error("the ServiceAccount mounts its token")
					}
				}
				pod, _ := at(o, "spec", "template", "spec").(object)
				if pod == nil {
					continue
				}
				pods++
				name := at(o, "metadata", "name")
				want := func(what string, got, expected any) {
					if got != expected {
						t.Errorf("%s: %s is %v, want %v", name, what, got, expected)
					}
				}
				want("automountServiceAccountToken", pod["automountServiceAccountToken"], false)
				want("runAsNonRoot", at(pod, "securityContext", "runAsNonRoot"), true)
				want("seccomp", at(pod, "securityContext", "seccompProfile", "type"), "RuntimeDefault")
				for _, forbidden := range []string{"hostNetwork", "hostPID", "hostIPC", "initContainers"} {
					want(forbidden, pod[forbidden], nil)
				}
				for _, v := range list(pod["volumes"]) {
					want("hostPath", at(v, "hostPath"), nil)
				}
				for _, c := range list(pod["containers"]) {
					want("allowPrivilegeEscalation", at(c, "securityContext", "allowPrivilegeEscalation"), false)
					want("readOnlyRootFilesystem", at(c, "securityContext", "readOnlyRootFilesystem"), true)
					want("privileged", at(c, "securityContext", "privileged"), nil)
					if drop := list(at(c, "securityContext", "capabilities", "drop")); len(drop) != 1 || drop[0] != "ALL" {
						t.Errorf("%s: drops %v", name, drop)
					}
					if at(c, "resources", "limits", "memory") == nil || at(c, "resources", "requests", "memory") == nil {
						t.Errorf("%s: no memory request or limit", name)
					}
					for _, e := range list(at(c, "env")) {
						variable, _ := at(e, "name").(string)
						secret := strings.Contains(variable, "DATABASE") || strings.Contains(variable, "PASSWORD")
						if secret && at(e, "valueFrom", "secretKeyRef") == nil {
							t.Errorf("%s: %s does not come from a Secret", name, variable)
						}
					}
				}
			}
			if pods != 2 {
				t.Errorf("%d pod templates, want the server and the migration", pods)
			}
		})
	}
}

// Only the migration knows the owner of the tables.
func TestServerNeverGetsTheOwner(t *testing.T) {
	for _, set := range sets {
		for _, o := range byKind(objects(t, values(set)...), "Deployment") {
			text, _ := yaml.Marshal(o)
			if bytes.Contains(text, []byte("OWNER")) || bytes.Contains(text, []byte("owner-url")) {
				t.Errorf("%s: the server names the owner", set)
			}
		}
	}
}

// Port 9090 is for the kubelet alone: no Service, no route, no hole in the network policy.
func TestOpsPortStaysInside(t *testing.T) {
	for _, set := range sets {
		all := objects(t, values(set)...)
		for _, o := range append(byKind(all, "Ingress"), byKind(all, "HTTPRoute")...) {
			text, _ := yaml.Marshal(o)
			if bytes.Contains(text, []byte("-ops")) || bytes.Contains(text, []byte("9090")) {
				t.Errorf("%s: %s points at the ops port", set, o["kind"])
			}
		}
		for _, o := range byKind(all, "Service") {
			if ports := list(at(o, "spec", "ports")); len(ports) != 1 || at(ports[0], "targetPort") != "http" {
				t.Errorf("%s: the Service %v has %v", set, at(o, "metadata", "name"), ports)
			}
		}
	}
	policy := byKind(objects(t, values("minimal")...), "NetworkPolicy")[0]
	if rules := list(at(policy, "spec", "ingress")); len(rules) != 1 || at(list(at(rules[0], "ports"))[0], "port") != "http" {
		t.Errorf("only the pages are open, got %v", rules)
	}
}

// OpenTelemetry is configured by its standard variables, only when there is somewhere to send to.
func TestTelemetry(t *testing.T) {
	variables := func(args []string) map[string]any {
		found := map[string]any{}
		for _, e := range list(at(list(at(byKind(objects(t, args...), "Deployment")[0], "spec", "template", "spec", "containers"))[0], "env")) {
			if name, _ := at(e, "name").(string); strings.HasPrefix(name, "OTEL_") {
				if found[name] = at(e, "value"); found[name] == nil {
					found[name] = at(e, "valueFrom", "secretKeyRef", "name")
				}
			}
		}
		return found
	}
	if got := variables(values("minimal")); len(got) != 0 {
		t.Errorf("without an endpoint: %v", got)
	}
	got := variables(values("complete"))
	for name, want := range map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector.monitoring:4317",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc",
		"OTEL_EXPORTER_OTLP_HEADERS":  "nosquare-telemetry",
		"OTEL_SERVICE_NAME":           "buildings",
		"OTEL_RESOURCE_ATTRIBUTES":    "deployment.environment.name=production,service.namespace=web",
		"OTEL_TRACES_SAMPLER":         "parentbased_traceidratio",
		"OTEL_TRACES_SAMPLER_ARG":     "0.1",
	} {
		if got[name] != want {
			t.Errorf("%s is %v, want %s", name, got[name], want)
		}
	}
}

// The network policy opens the port of the endpoint, unless another one is set.
func TestCollectorPort(t *testing.T) {
	for _, c := range []struct {
		set  []string
		want int
	}{
		{[]string{"telemetry.endpoint=http://collector:4317"}, 4317},
		{[]string{"telemetry.endpoint=https://collector.example.org"}, 443},
		{[]string{"telemetry.endpoint=http://collector:80", "networkPolicy.telemetry.port=4318"}, 4318},
	} {
		args := values("minimal")
		for _, s := range c.set {
			args = append(args, "--set", s)
		}
		var ports []any
		for _, rule := range list(at(byKind(objects(t, args...), "NetworkPolicy")[0], "spec", "egress")) {
			ports = append(ports, at(list(at(rule, "ports"))[0], "port"))
		}
		if !slices.Contains(ports, any(c.want)) {
			t.Errorf("%v: open ports %v, want %d", c.set, ports, c.want)
		}
	}
}

// Values of charts before this one still install.
func TestIgnoredValuesStillInstall(t *testing.T) {
	all := objects(t, append(values("minimal"), "--set", "serviceMonitor.enabled=true", "--set", "serviceMonitor.interval=30s",
		"--set", "networkPolicy.metricsFrom[0].namespaceSelector.matchLabels.name=monitoring")...)
	if len(byKind(all, "ServiceMonitor")) != 0 {
		t.Error("a ServiceMonitor without /metrics")
	}
}

func TestMistakesStopWithAMessage(t *testing.T) {
	base := "baseURL=https://nosquare.example.org"
	for name, c := range map[string]struct {
		set  []string
		want string
	}{
		"no address":            {[]string{"replicas=1"}, "baseURL is required"},
		"address with a path":   {[]string{"baseURL=https://example.org/nosquare"}, "baseURL"},
		"unknown value":         {[]string{base, "replica=2"}, "replica"},
		"unknown nested value":  {[]string{base, "networkPolicy.ingresFrom=x"}, "ingresFrom"},
		"port as text":          {[]string{base, "smtp.port=mail"}, "/smtp/port"},
		"digest without sha256": {[]string{base, "image.digest=abc"}, "/image/digest"},
		"password in values":    {[]string{base, "settings.NOSQUARE_SMTP_PASSWORD=x"}, "put it into a Secret"},
		"database in values":    {[]string{base, "settings.NOSQUARE_DATABASE_URL=x"}, "put it into a Secret"},
		"ingress without proxy": {[]string{base, "ingress.enabled=true"}, "NOSQUARE_TRUSTED_PROXIES"},
		"ingress open to all":   {[]string{base, "ingress.enabled=true", "settings.NOSQUARE_TRUSTED_PROXIES=10.0.0.0/8"}, "networkPolicy.ingressFrom"},
		"token in settings":     {[]string{base, "settings.OTEL_EXPORTER_OTLP_HEADERS=a"}, "telemetry.headersSecret"},
		"login in the endpoint": {[]string{base, "telemetry.endpoint=http://user:password@collector:4318"}, "/telemetry/endpoint"},
		"owner in extraEnv":     {[]string{base, "extraEnv[0].name=NOSQUARE_DATABASE_OWNER_URL", "extraEnv[0].valueFrom.secretKeyRef.name=x"}, "extraEnv"},
		"token in extraEnv":     {[]string{base, "extraEnv[0].name=OTEL_EXPORTER_OTLP_HEADERS", "extraEnv[0].value=a"}, "extraEnv"},
		"component as a label":  {[]string{base, `podLabels.app\.kubernetes\.io/component=other`}, "podLabels"},
		"route without gateway": {[]string{base, "httpRoute.enabled=true"}, "httpRoute.parentRefs"},
		"mail without sender":   {[]string{base, "smtp.host=mail"}, "smtp.from"},
	} {
		t.Run(name, func(t *testing.T) {
			var args []string
			for _, s := range c.set {
				args = append(args, "--set", s)
			}
			if _, err := render(t, chart, args...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want a message with %q", err, c.want)
			}
		})
	}
}

func serverImage(t *testing.T, dir string, args ...string) string {
	t.Helper()
	text, err := render(t, dir, append(args, "--show-only", "templates/deployment.yaml")...)
	if err != nil {
		t.Fatal(err)
	}
	var o object
	if err := yaml.Unmarshal([]byte(text), &o); err != nil {
		t.Fatal(err)
	}
	image, _ := at(list(at(o, "spec", "template", "spec", "containers"))[0], "image").(string)
	return image
}

// A released chart names its image by digest, unless the values ask for another image.
func TestReleasedChartPinsItsImage(t *testing.T) {
	released := filepath.Join(t.TempDir(), chart)
	if err := os.CopyFS(released, os.DirFS(chart)); err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(released, "image.digest"), []byte(digest+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		set    string
		pinned bool
	}{
		{"replicas=1", true}, {"image.tag=mine", false}, {"image.repository=registry.example.org/nosquare", false},
	} {
		image := serverImage(t, released, append(values("minimal"), "--set", c.set)...)
		if got := strings.HasSuffix(image, "@"+digest); got != c.pinned {
			t.Errorf("%s: image %s", c.set, image)
		}
	}
	other := "sha256:" + strings.Repeat("b", 64)
	if image := serverImage(t, released, append(values("minimal"), "--set", "image.digest="+other)...); image != "ghcr.io/layer87-labs/nosquare@"+other {
		t.Errorf("own digest: %s", image)
	}
}

func TestWaitBeforeStopNeedsKubernetes130(t *testing.T) {
	for version, want := range map[string]bool{"1.29.0": false, "1.30.0": true} {
		text, err := render(t, chart, append(values("minimal"), "--kube-version", version)...)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(text, "preStop:"); got != want {
			t.Errorf("Kubernetes %s: preStop %v", version, got)
		}
	}
}

// The schemas of the APIs lie in testdata/schemas, byte for byte and under the same path as on this host, commit included.
// So no run depends on a download, and another commit or a new kind of object fails until somebody writes them again.
const (
	schemaHost = "https://raw.githubusercontent.com/"
	schemaDir  = "testdata/schemas/"
	schemaSums = schemaDir + "SHA256SUMS"
)

// schemaPlaces are the patterns of kubeconform, asked in this order.
var schemaPlaces = []string{
	"yannh/kubernetes-json-schema/e62c03bd5a52fd34ff6ac28d083e2a300e0ae7c1/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json",
	"datreeio/CRDs-catalog/b47880ea17febcd167ee477066b2dee882a5c37a/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json",
}

// The oldest Kubernetes the chart accepts and the newest tested.
var kubernetes = []string{"1.27.0", "1.36.0"}

// schemaPaths returns where the schema of an object can be, filled in as kubeconform does it.
func schemaPaths(t *testing.T, version string, o object) (paths []string) {
	t.Helper()
	apiVersion, _ := o["apiVersion"].(string)
	kind, _ := o["kind"].(string)
	group, api, ok := strings.Cut(apiVersion, "/")
	if !ok {
		group, api = "", apiVersion
	}
	suffix := "-" + api
	if first, _, _ := strings.Cut(group, "."); first != "" {
		suffix = "-" + first + suffix
	}
	for _, place := range schemaPlaces {
		var path strings.Builder
		if err := template.Must(template.New("").Parse(place)).Execute(&path, map[string]string{
			"NormalizedKubernetesVersion": "v" + version, "StrictSuffix": "-strict", "KindSuffix": suffix,
			"ResourceKind": strings.ToLower(kind), "Group": group, "ResourceAPIVersion": api,
		}); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path.String())
	}
	return paths
}

// download returns nil when there is no such file; every other problem ends the test.
func download(t *testing.T, path string) []byte {
	t.Helper()
	client := http.Client{Timeout: time.Minute}
	response, err := client.Get(schemaHost + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil
	}
	data, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s, %v", path, response.Status, err)
	}
	return data
}

// writeSchemas downloads what the manifests need, with the licences, and replaces what is there.
func writeSchemas(t *testing.T, needed [][]string) {
	t.Helper()
	files := map[string][]byte{}
	for _, place := range schemaPlaces {
		parts := strings.SplitN(place, "/", 4)
		needed = append(needed, []string{strings.Join(parts[:3], "/") + "/LICENSE"})
	}
	for _, paths := range needed {
		found := false
		for _, path := range paths {
			if files[path] == nil {
				files[path] = download(t, path)
			}
			if found = files[path] != nil; found {
				break
			}
			delete(files, path)
		}
		if !found {
			t.Fatalf("not on %s: %v", schemaHost, paths)
		}
	}
	if err := os.RemoveAll(schemaDir); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, path := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(files[path]), path)
		if err := os.MkdirAll(filepath.Dir(schemaDir+path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(schemaDir+path, files[path], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(schemaSums, []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Exactly the schemas that the manifests need are there, from the pinned commits and unchanged.
func TestSchemasAreComplete(t *testing.T) {
	const again = "go test -tags chart ./deploy/helm -run SchemasAreComplete -update"
	var needed [][]string
	for _, version := range kubernetes {
		for _, set := range sets {
			for _, o := range objects(t, append(values(set), "--kube-version", version)...) {
				needed = append(needed, schemaPaths(t, version, o))
			}
		}
	}
	if *update {
		writeSchemas(t, needed)
	}
	data, err := os.ReadFile(schemaSums)
	if err != nil {
		t.Fatal(err)
	}
	unused := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		sum, path, _ := strings.Cut(strings.TrimSpace(line), "  ")
		unused[path] = true
		file, err := os.ReadFile(schemaDir + path)
		if err != nil {
			t.Errorf("%v: %s", err, again)
		} else if fmt.Sprintf("%x", sha256.Sum256(file)) != sum {
			t.Errorf("%s was changed: %s", path, again)
		}
	}
	listed := maps.Clone(unused)
	for _, paths := range needed {
		i := slices.IndexFunc(paths, func(path string) bool { return listed[path] })
		if i < 0 {
			t.Errorf("no schema for %s: %s", paths[0], again)
			continue
		}
		delete(unused, paths[i])
	}
	for path := range unused {
		if filepath.Base(path) != "LICENSE" {
			t.Errorf("nothing needs %s: %s", path, again)
		}
	}
	if err := filepath.WalkDir(schemaDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == filepath.Clean(schemaSums) {
			return err
		}
		if name := strings.TrimPrefix(filepath.ToSlash(path), schemaDir); !listed[name] {
			t.Errorf("%s is not in SHA256SUMS: %s", name, again)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Every manifest is what its API says. kubeconform gets files only, and fails when a schema is missing.
func TestManifestsMatchTheirSchemas(t *testing.T) {
	kubeconform := os.Getenv("NOSQUARE_KUBECONFORM")
	if kubeconform == "" {
		t.Skip("NOSQUARE_KUBECONFORM is not set")
	}
	for _, version := range kubernetes {
		for _, set := range sets {
			text, err := render(t, chart, append(values(set), "--kube-version", version)...)
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"-strict", "-summary", "-kubernetes-version", version}
			for _, place := range schemaPlaces {
				args = append(args, "-schema-location", schemaDir+place)
			}
			cmd := exec.Command(kubeconform, args...)
			cmd.Stdin = strings.NewReader(text)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s on %s: %s", set, version, out)
			}
		}
	}
}

type value struct{ name, fallback, comment string }

// leaves lists the settings of values.yaml: a map with a comment of its own, and everything that is no block map, is
// one setting.
func leaves(t *testing.T, prefix string, m *yaml.Node) (found []value) {
	t.Helper()
	for i := 0; i < len(m.Content); i += 2 {
		key, v := m.Content[i], m.Content[i+1]
		comment := v.LineComment
		if comment == "" {
			comment = key.LineComment
		}
		name := prefix + key.Value
		if v.Kind == yaml.MappingNode && v.Style&yaml.FlowStyle == 0 && comment == "" {
			found = append(found, leaves(t, name+".", v)...)
			continue
		}
		if comment == "" {
			t.Errorf("values.yaml: %s has no comment on its line", name)
		}
		fallback := *v
		fallback.HeadComment, fallback.LineComment, fallback.FootComment = "", "", ""
		if fallback.Kind != yaml.ScalarNode {
			fallback.Style = yaml.FlowStyle
			plain(&fallback)
		}
		text, err := yaml.Marshal(&fallback)
		if err != nil {
			t.Fatal(err)
		}
		found = append(found, value{name, strings.Join(strings.Fields(string(text)), " "), strings.TrimSpace(strings.TrimPrefix(comment, "#"))})
	}
	return found
}

func plain(n *yaml.Node) {
	for _, c := range n.Content {
		c.HeadComment, c.LineComment, c.FootComment = "", "", ""
		if c.Kind != yaml.ScalarNode {
			c.Style = yaml.FlowStyle
		}
		plain(c)
	}
}

func settings(t *testing.T) []value {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	return leaves(t, "", document.Content[0])
}

func TestValuesTableIsCurrent(t *testing.T) {
	const begin, end = "<!-- values: written by chart_test.go -->\n", "<!-- end of values -->\n"
	table := "| Value | Default | Meaning |\n|---|---|---|\n"
	cell := strings.NewReplacer("|", "\\|").Replace
	for _, v := range settings(t) {
		table += "| `" + v.name + "` | `" + cell(v.fallback) + "` | " + cell(v.comment) + " |\n"
	}
	path := filepath.Join(chart, "README.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head, rest, ok := strings.Cut(string(data), begin)
	written, tail, ok2 := strings.Cut(rest, end)
	if !ok || !ok2 {
		t.Fatal("the README has no place for the table")
	}
	if *update {
		if err := os.WriteFile(path, []byte(head+begin+table+end+tail), 0o644); err != nil {
			t.Fatal(err)
		}
	} else if written != table {
		t.Error("the table of values is stale: go test -tags chart ./deploy/helm -run ValuesTable -update")
	}
}

// The schema knows exactly the values that values.yaml has, so that a new one cannot be forgotten.
func TestSchemaHasEveryValue(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(chart, "values.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema object
	if err := yaml.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	var known []string
	for name, property := range at(schema, "properties").(object) {
		if at(property, "deprecated") != true {
			known = append(known, name)
		}
	}
	used := []string{"global"}
	for _, v := range settings(t) {
		top, _, _ := strings.Cut(v.name, ".")
		used = append(used, top)
		path := []string{}
		for _, part := range strings.Split(v.name, ".") {
			path = append(path, "properties", part)
		}
		if at(schema, path...) == nil {
			t.Errorf("the schema does not know %s", v.name)
		}
	}
	slices.Sort(known)
	slices.Sort(used)
	if used = slices.Compact(used); !slices.Equal(known, used) {
		t.Errorf("schema and values.yaml differ:\n%v\n%v", known, used)
	}
}
