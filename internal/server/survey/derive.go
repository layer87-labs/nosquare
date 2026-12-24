package survey

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/product"
)

var (
	// ErrBusy means that the queue is full; trying again later helps.
	ErrBusy = errors.New("too many computations are waiting")
	// ErrTimeout means that this building takes longer than a run may take; trying again does not help.
	ErrTimeout = errors.New("the computation takes too long")
	// ErrMemory means the same for memory.
	ErrMemory = errors.New("the computation takes too much memory")
)

const perAccount = 9 // one running and eight waiting: an AI asks several things at once

// Limits of the pool and of one building.
type Limits struct {
	Program        string // that knows Command; empty for the running one
	Workers, Queue int
	Wait           time.Duration // in the queue
	Timeout        time.Duration // of one run
	Memory         int64         // of one run
	Result         int64         // bytes of geometry, not compressed

	Bytes                 int64 // of all files
	Files                 int
	Weight                int     // values in the files, see weight
	Number                float64 // largest absolute value
	Objects, Observations int
	Rooms, Corners, Keys  int // see building.Limits
	Problems              int // reported at once
}

// LimitsOf returns the limits an instance is configured with.
func LimitsOf(c config.Limits) Limits {
	return Limits{
		Workers: c.DeriveWorkers, Queue: c.DeriveQueue, Wait: c.DeriveWait, Timeout: c.DeriveTimeout,
		Memory: c.DeriveMemory, Result: c.DeriveResult, Bytes: c.UnpackedBytes, Files: c.Files,
		Weight: c.Values, Number: float64(c.Number), Objects: c.Objects, Observations: c.Observations,
		Rooms: c.Rooms, Corners: c.Corners, Keys: c.Keys, Problems: c.Problems,
	}
}

// Pool runs the core in processes of its own, a few at a time and one per account.
type Pool struct {
	limits  Limits
	log     *slog.Logger
	slots   chan struct{}
	young   chan struct{} // slots that newcomers may have, one less than all
	mu      sync.Mutex
	waiting int // calls
	queued  int // those of newcomers among them
	fresh   int // newcomers among the accounts
	account map[string]*turn
	seconds obs.Timer
	results obs.Counter
}

type turn struct {
	slot  chan struct{} // one run at a time
	users int
	young bool
}

// NewPool prepares the workers.
func NewPool(limits Limits, log *slog.Logger, meter obs.Meter) *Pool {
	p := &Pool{limits: limits, log: log, slots: make(chan struct{}, limits.Workers),
		young: make(chan struct{}, max(1, limits.Workers-1)), account: map[string]*turn{},
		seconds: meter.Timer(product.MetricPrefix+"derive.duration", "Duration of computations of a building."),
		results: meter.Counter("derive.runs", "run", "Computations of a building by result.", "result")}
	for _, result := range []string{"ok", "refused", "failed", "timeout", "memory", "busy"} {
		p.results.Zero(result)
	}
	meter.Level("derive.waiting", "{run}", "Computations that wait for a worker.", func() int64 {
		p.mu.Lock()
		defer p.mu.Unlock()
		return int64(p.waiting)
	})
	meter.Level("derive.running", "{run}", "Computations at the moment.", func() int64 { return int64(len(p.slots)) })
	meter.Level("derive.workers", "{run}", "Computations that can run at a time.", func() int64 { return int64(limits.Workers) })
	return p
}

// Derive checks a state of a building and computes its geometry on behalf of an account, in a process of its own.
// When the caller goes away or the time is over, the process is killed and its slot is free at once.
func (p *Pool) Derive(ctx context.Context, account string, in Input) (*Result, error) {
	return p.DeriveFrom(ctx, account, func() (Input, error) { return in, nil })
}

// DeriveFrom loads the input only when it is its turn, so that nothing large waits in the queue.
func (p *Pool) DeriveFrom(ctx context.Context, account string, load func() (Input, error)) (*Result, error) {
	_, entered := obs.Step(ctx, "wait for a worker")
	release, err := p.enter(ctx, account)
	entered()
	if err != nil {
		if errors.Is(err, ErrBusy) {
			p.results.Inc(ctx, "busy")
		}
		return nil, err
	}
	defer release()
	in, err := load()
	if err != nil {
		return nil, err
	}
	begin := time.Now()
	_, computed := obs.Step(ctx, "compute")
	a, err := p.run(ctx, job{p.limits, in})
	computed()
	p.seconds.Observe(ctx, time.Since(begin))
	switch {
	case errors.Is(err, ErrTimeout):
		p.results.Inc(ctx, "timeout")
	case errors.Is(err, ErrMemory):
		p.results.Inc(ctx, "memory")
	case err != nil:
		p.results.Inc(ctx, "failed")
	case len(a.Problems) > 0:
		p.results.Inc(ctx, "refused")
		var list fault.List
		for i := range a.Problems {
			list = append(list, &a.Problems[i])
		}
		return nil, list
	case a.Result == nil:
		p.results.Inc(ctx, "failed")
		return nil, fmt.Errorf("the core failed: %s", a.Failure)
	default:
		if in.Tool != nil { // the process has checked it, but it is the one that reads foreign files
			if err := a.Result.fits(); err != nil {
				p.results.Inc(ctx, "refused")
				return nil, err
			}
		}
		p.results.Inc(ctx, "ok")
	}
	return a.Result, err
}

func (p *Pool) run(ctx context.Context, j job) (a answer, err error) {
	running, cancel := context.WithTimeout(ctx, p.limits.Timeout)
	defer cancel()
	name := p.limits.Program
	if name == "" {
		name = itself
	}
	seconds := int(p.limits.Timeout/time.Second) + 1
	cmd := exec.CommandContext(running, name, Command, strconv.FormatInt(p.limits.Memory, 10), strconv.Itoa(seconds))
	cmd.Env = []string{"GOMAXPROCS=2"} // and nothing else, above all not the password of the database
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return a, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return a, err
	}
	var messages tail
	cmd.Stderr = &messages
	if err := cmd.Start(); err != nil {
		return a, fmt.Errorf("start a computation: %w", err)
	}
	go func() { // the process may end before it has read everything; its exit tells more than this error
		_ = gob.NewEncoder(stdin).Encode(j)
		_ = stdin.Close()
	}()
	// what the job itself allows, and some room for names, problems and the format
	broken := gob.NewDecoder(io.LimitReader(stdout, p.limits.Result+p.limits.Bytes+(4<<20))).Decode(&a)
	if broken != nil {
		cancel() // nothing more to expect; also ends a process that writes without end
	}
	exit := cmd.Wait()
	early := errors.Is(broken, io.EOF) || errors.Is(broken, io.ErrUnexpectedEOF)
	switch {
	case ctx.Err() != nil:
		return a, ctx.Err()
	case broken == nil:
		return a, nil
	case errors.Is(running.Err(), context.DeadlineExceeded), early && endedBy(cmd.ProcessState, "CPU time limit exceeded"):
		return a, ErrTimeout
	case early && endedBy(cmd.ProcessState, "killed"): // by the kernel, because the container is out of memory
		return a, ErrMemory
	case messages.about("out of memory", "cannot allocate memory", "failed to create new OS thread", "SIGSEGV: segmentation violation\nPC="):
		// the last one is the runtime itself, when it finds no memory at a place where it does not check
		return a, ErrMemory
	}
	p.log.ErrorContext(ctx, "a computation ended without a result", "result", fmt.Sprint(exit), "stack", messages.trace())
	return a, errors.New("a computation ended without a result")
}

func endedBy(state *os.ProcessState, signal string) bool {
	return state != nil && strings.Contains(state.String(), signal)
}

// tail keeps the beginning of what a process has to say, where the Go runtime names the reason of its end.
type tail struct{ bytes.Buffer }

func (t *tail) Write(data []byte) (int, error) {
	t.Buffer.Write(data[:min(len(data), 4096-min(4096, t.Len()))])
	return len(data), nil
}

// trace leaves out what may quote a building, such as the value of a panic.
func (t *tail) trace() string {
	var lines []string
	for line := range strings.Lines(t.String()) {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "fatal error: ") || strings.HasPrefix(line, "compute: ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

func (t *tail) about(texts ...string) bool {
	return slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(t.String(), text) })
}

type newcomer struct{}

// AsNewcomer marks what is asked for by one of the accounts that anybody can make many of. All of them together get one
// worker less than there are, if there is more than one, and half of the queue.
func AsNewcomer(ctx context.Context) context.Context { return context.WithValue(ctx, newcomer{}, true) }

// enter waits for a slot. An account has one place in the queue, however many calls it has there: they take turns behind
// it, so many calls of one account neither fill the queue nor delay another one by more than a run.
// All second calls together are limited as well, because a call that waits keeps its request in memory; those of newcomers
// get half of that.
func (p *Pool) enter(ctx context.Context, account string) (release func(), err error) {
	young := ctx.Value(newcomer{}) != nil
	p.mu.Lock()
	own, ok := p.account[account]
	if !ok {
		if len(p.account) >= p.limits.Workers+p.limits.Queue || young && p.fresh >= cap(p.young)+(p.limits.Queue+1)/2 {
			p.mu.Unlock()
			return nil, ErrBusy
		}
		own = &turn{slot: make(chan struct{}, 1), young: young}
		p.account[account] = own
		if young {
			p.fresh++
		}
	}
	if own.users >= perAccount || own.users > 0 && (p.waiting >= 2*p.limits.Queue || own.young && p.queued >= p.limits.Queue) {
		p.mu.Unlock()
		return nil, ErrBusy
	}
	p.waiting++
	if own.young {
		p.queued++
	}
	own.users++
	p.mu.Unlock()

	leave := func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if own.users--; own.users == 0 {
			delete(p.account, account)
			if own.young {
				p.fresh--
			}
		}
	}
	defer func() {
		p.mu.Lock()
		p.waiting--
		if own.young {
			p.queued--
		}
		p.mu.Unlock()
	}()
	patience := time.NewTimer(p.limits.Wait)
	defer patience.Stop()
	// first the turn of the account, then that of the newcomers, so that nobody holds a worker while waiting
	places := []chan struct{}{own.slot, p.slots}
	if young {
		places = []chan struct{}{own.slot, p.young, p.slots}
	}
	taken := 0
	free := func() {
		for _, place := range slices.Backward(places[:taken]) {
			<-place
		}
		leave()
	}
	for _, place := range places {
		select {
		case place <- struct{}{}:
			taken++
		case <-patience.C:
			free()
			return nil, ErrBusy
		case <-ctx.Done():
			free()
			return nil, ctx.Err()
		}
	}
	return free, nil
}
