package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var (
	goInModule = regexp.MustCompile(`(?m)^go (\d+\.\d+)\.(\d+)$`)
	goInImage  = regexp.MustCompile(`golang:\d+\.\d+\.\d+-alpine@sha256:[0-9a-f]{64}`)
)

// proposeGo opens a pull request with the newest patch version of the release line of Go in use. Dependabot knows the
// image, but not that go.mod has to say the same.
func proposeGo(hub github) error {
	module, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	line := goInModule.FindStringSubmatch(string(module))
	if line == nil {
		return errors.New("go.mod names no version of Go")
	}
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Get("https://go.dev/dl/?mode=json")
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	var releases []struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(response.Body).Decode(&releases); err != nil {
		return err
	}
	var newest string
	for _, r := range releases {
		if strings.HasPrefix(r.Version, "go"+line[1]+".") {
			newest = strings.TrimPrefix(r.Version, "go")
		}
	}
	if newest == "" {
		return fmt.Errorf("the release line %s of Go gets no more fixes: change to a newer one", line[1])
	}
	if newest == line[1]+"."+line[2] {
		fmt.Println("Go", newest, "is the newest")
		return nil
	}
	out, err := exec.Command("docker", "buildx", "imagetools", "inspect", "golang:"+newest+"-alpine", "--format", "{{.Manifest.Digest}}").Output()
	digest := strings.TrimSpace(string(out))
	if err != nil || !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(digest) {
		fmt.Println("there is no image of Go", newest, "yet")
		return nil
	}
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		return err
	}
	if len(goInImage.FindAll(dockerfile, -1)) != 1 {
		return errors.New("the Dockerfile does not name one image of Go")
	}
	return hub.propose(proposal{
		Head:  goHead + newest,
		Title: "fix(deps): Go " + newest,
		Body:  "The newest patch version of Go, in `go.mod` and in the `Dockerfile`. It is merged when the checks are green. What is new: https://go.dev/doc/devel/release\n",
		Label: "dependencies",
		Files: map[string]string{
			"go.mod":     goInModule.ReplaceAllString(string(module), "go "+newest),
			"Dockerfile": goInImage.ReplaceAllString(string(dockerfile), "golang:"+newest+"-alpine@"+digest),
		},
	})
}
