package survey

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
)

// The office is the largest example. Its pictures need no more than three quarters of what a process may have, so a larger
// building has room too.
func TestPicturesLeaveMemoryFree(t *testing.T) {
	l := usual()
	l.Memory = l.Memory / 4 * 3
	l.Timeout = time.Minute // a busy machine is no reason to fail
	p := pool(l)
	files := large(t)
	for _, args := range []string{`{}`, `{"storey":"s-level-1"}`} {
		r, err := p.Ask(t.Context(), "ada", question("v1", files, ToolShow, args, "en"))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if len(r.Pictures) != 1 || len(r.Pictures[0]) > maxPicture {
			t.Errorf("%s: %d pictures", args, len(r.Pictures))
		}
	}
}

func TestShowTheBuilding(t *testing.T) {
	l := usual()
	l.Timeout = time.Minute
	p := pool(l)
	files := example(t, "detached-house")
	ask := func(args, language string) (*Result, error) {
		return p.Ask(t.Context(), "ada", question("v1", files, ToolShow, args, language))
	}
	r, err := ask(`{"planned":"with"}`, "de")
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Of      string
		Planned []struct{ ID string }
		Remarks []string
	}
	if err := json.Unmarshal(r.Answer, &seen); err != nil || seen.Of != "house" || len(seen.Planned) != 1 || !strings.Contains(strings.Join(seen.Remarks, " "), "Geplantes ist durchsichtig") {
		t.Errorf("%v %s", err, r.Answer)
	}
	without, err := ask(`{"planned":"without"}`, "de")
	if err != nil || bytes.Equal(without.Pictures[0], r.Pictures[0]) || strings.Contains(string(without.Answer), "e-solar-1") {
		t.Errorf("without the plan: %v", err)
	}
	if again, err := ask(`{}`, "de"); err != nil || !bytes.Equal(again.Pictures[0], r.Pictures[0]) {
		t.Errorf("another picture of the same: %v", err)
	}
	for args, code := range map[string]fault.Code{`{"planned":"maybe"}`: fault.Usage, `{"of":"attic"}`: fault.Usage, `{"room":"r-none"}`: fault.Ref, `[]`: fault.Usage} {
		if r, err := ask(args, "en"); r != nil || !strings.Contains(err.Error(), string(code)) {
			t.Errorf("%s: %v", args, err)
		}
	}
	// lines of which nobody knows the course are not drawn, and the picture says so
	if r, err = ask(`{"room":"r-living"}`, "en"); err != nil || !strings.Contains(string(r.Answer), "somebody came across are not in the picture") {
		t.Errorf("found lines are not named: %v", err)
	}
}

// What is recorded and has no place is not in the geometry at all. The picture must not look complete then.
func TestWhatHasNoPlaceIsNamed(t *testing.T) {
	l := usual()
	l.Timeout = time.Minute
	p := pool(l)
	files := example(t, "detached-house")
	drop := func(path string, targets ...string) {
		t.Helper()
		var left []string
		n := 0
		for line := range strings.Lines(string(files[path])) {
			if slices.ContainsFunc(targets, func(id string) bool { return strings.Contains(strings.ReplaceAll(line, " ", ""), `"target":"`+id+`"`) }) {
				n++
				continue
			}
			left = append(left, line)
		}
		if n < len(targets) {
			t.Fatalf("%d rows about %v", n, targets)
		}
		files[path] = []byte(strings.Join(left, ""))
	}
	drop("observations/2026-01-12-objects.jsonl", "e-corner-bench-1", "e-table-1", "e-chair-1", "e-kitchen-base-1")
	drop("observations/plan.jsonl", "n-cooker")
	lost := func(args string) string {
		t.Helper()
		r, err := p.Ask(t.Context(), "ada", question("v1", files, ToolShow, args, "en"))
		if err != nil {
			t.Fatal(err)
		}
		var seen struct {
			NotDrawn []struct{ ID, Why string } `json:"not_drawn"`
		}
		if err := json.Unmarshal(r.Answer, &seen); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(seen.NotDrawn)
	}
	for _, args := range []string{`{"storey":"s-ground"}`, `{"room":"r-kitchen"}`} {
		got := lost(args)
		for _, id := range []string{"e-corner-bench-1", "e-table-1", "e-chair-1", "e-kitchen-base-1", "n-cooker", "g-circuit-cooker-1"} {
			if !strings.Contains(got, "{"+id) {
				t.Errorf("%s: %s is gone without a word: %s", args, id, got)
			}
		}
	}
	for _, args := range []string{`{"storey":"s-upper"}`, `{"room":"r-living"}`, `{}`} {
		if got := lost(args); strings.Contains(got, "e-table-1") {
			t.Errorf("%s: what is somewhere else is named: %s", args, got)
		}
	}
}

// Threat: pictures of several accounts hold every worker, and who only asks how things stand waits for all of them.
func TestPicturesLeaveAWorkerFree(t *testing.T) {
	l := usual()
	l.Timeout = time.Minute
	p := pool(l)
	files := example(t, "detached-house")
	p.pictures <- struct{}{} // somebody's picture is being drawn
	done := make(chan error, 2)
	for _, account := range []string{"ada", "bob"} {
		go func() {
			_, err := p.Ask(t.Context(), account, question("v1", files, ToolShow, `{}`, "en"))
			done <- err
		}()
	}
	inQueue(t, p, 2)
	if len(p.slots) != 0 {
		t.Error("a picture that waits holds a worker")
	}
	for _, account := range []string{"ada", "carol"} { // the account that waits for a picture is not held up either
		if _, err := p.Ask(t.Context(), account, question("v1", files, ToolStatus, `{}`, "en")); err != nil {
			t.Errorf("%s: %v", account, err)
		}
	}
	if len(done) != 0 {
		t.Error("two pictures at once")
	}
	<-p.pictures
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	ends(t, p)
}

// Pictures of one account share a process, but only a few, and no quick question waits behind them.
func TestFewPicturesTogether(t *testing.T) {
	l := usual()
	l.Timeout = time.Minute
	count := started(t, &l, "sleep 1; "+whole)
	p := pool(l)
	files := example(t, "detached-house")
	var list []Question
	for range 5 {
		list = append(list, question("v1", files, ToolShow, `{"room":"r-living"}`, "en"))
	}
	for i, x := range together(t, p, "ada", list...) {
		if x.err != nil {
			t.Errorf("%d: %v", i, x.err)
		}
	}
	if n := count(); n != 2 {
		t.Errorf("%d processes for 5 pictures", n)
	}
	together(t, p, "ada", list[0], question("v1", files, ToolStatus, `{}`, "en"), list[1])
	if n := count(); n != 5 {
		t.Errorf("%d processes: a question waits until all pictures are done", n-2)
	}
	ends(t, p)
}

// Only work counts: a busy machine is no reason to refuse a picture, and a drawing without end is stopped.
func TestWorkEndsAndWaitingDoesNot(t *testing.T) {
	idle, stop := working(t.Context(), 200*time.Millisecond)
	defer stop()
	time.Sleep(500 * time.Millisecond)
	if idle.Err() != nil {
		t.Error("waiting counts as work")
	}
	busy, stop := working(t.Context(), 200*time.Millisecond)
	defer stop()
	for end := time.Now().Add(time.Minute); busy.Err() == nil; {
		if time.Now().After(end) {
			t.Fatal("work does not end")
		}
	}
}

// Threat: an account that computes something holds the only turn of the pictures while its own picture waits.
func TestAWaitingPictureHoldsUpNobody(t *testing.T) {
	l := usual()
	l.Timeout, l.Workers = time.Minute, 2
	p := pool(l)
	files := example(t, "detached-house")
	release, err := p.enter(t.Context(), "ada") // something else of ada is computed
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.Ask(t.Context(), "ada", question("v1", files, ToolShow, `{}`, "en"))
		done <- err
	}()
	inQueue(t, p, 1)
	time.Sleep(200 * time.Millisecond) // until it waits for the turn of ada
	if len(p.pictures) != 0 {
		t.Error("a picture that cannot begin holds the turn of the pictures")
	}
	if _, err := p.Ask(t.Context(), "bob", question("v1", files, ToolShow, `{}`, "en")); err != nil {
		t.Error(err)
	}
	if len(done) != 0 {
		t.Error("two computations of one account at once")
	}
	release()
	if err := <-done; err != nil {
		t.Error(err)
	}
	ends(t, p)
}

// Threat: a picture needs one place more than anything else, and on a busy server one of them is always taken. It has to
// wait in line like everybody and not begin anew each time.
func TestAPictureGetsItsTurnOnABusyServer(t *testing.T) {
	for name, ctx := range map[string]context.Context{"known": t.Context(), "new": AsNewcomer(t.Context())} {
		for _, others := range []string{ToolStatus, ToolShow} {
			t.Run(name+" "+others, func(t *testing.T) {
				l := usual()
				l.Workers, l.Queue, l.Wait = 2, 16, 20*time.Second
				p := pool(l)
				turnOf := func(account, tool string) error {
					own, leave, err := p.admit(ctx, account)
					if err != nil {
						return err
					}
					defer leave()
					free, err := p.wait(ctx, own, &call{Question: Question{Tool: Tool{Name: tool}}, done: make(chan struct{}), again: make(chan struct{}, 1)})
					if err != nil {
						return err
					}
					time.Sleep(5 * time.Millisecond) // it computes
					free()
					return nil
				}
				var all sync.WaitGroup
				end := make(chan struct{})
				endless := func(account, tool string) {
					all.Go(func() {
						for {
							select {
							case <-end:
								return
							default:
							}
							if err := turnOf(account, tool); err != nil {
								t.Errorf("%s of %s: %v", tool, account, err)
								return
							}
						}
					})
				}
				for _, account := range []string{"bob", "carol"} {
					endless(account, ToolStatus)
					endless(account, others)
				}
				endless("ada", ToolStatus)
				begin := time.Now()
				for range 10 {
					if err := turnOf("ada", ToolShow); err != nil {
						t.Errorf("no turn for a picture: %v", err)
						break
					}
				}
				t.Logf("10 pictures after %v", time.Since(begin))
				close(end)
				all.Wait()
				ends(t, p)
			})
		}
	}
}
