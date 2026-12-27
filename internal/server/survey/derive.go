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

// Unopened is why a building cannot be opened at all, unlike an answer to what somebody has asked for.
type Unopened struct{ Problem error }

func (u *Unopened) Error() string { return u.Problem.Error() }

func (u *Unopened) Unwrap() error { return u.Problem }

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
	limits   Limits
	log      *slog.Logger
	slots    chan struct{}
	young    chan struct{} // slots that newcomers may have, one less than all
	pictures chan struct{} // the one turn that all pictures of a building share, see ask.go
	mu       sync.Mutex
	waiting  int // calls
	queued   int // those of newcomers among them
	fresh    int // newcomers among the accounts
	account  map[string]*turn
	seconds  obs.Timer
	results  obs.Counter
}

type turn struct {
	slot  chan struct{} // one run at a time
	users int
	young bool
	// see ask.go
	held    int     // processes that hold the turn, also when the call that began one is gone
	calls   []*call // questions that no process has taken yet
	current *call   // what a process works on
	stop    func()  // ends that process
}

// NewPool prepares the workers.
func NewPool(limits Limits, log *slog.Logger, meter obs.Meter) *Pool {
	p := &Pool{limits: limits, log: log, slots: make(chan struct{}, limits.Workers),
		young: make(chan struct{}, max(1, limits.Workers-1)), pictures: make(chan struct{}, 1), account: map[string]*turn{},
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
	release, err := p.enter(ctx, account)
	if err != nil {
		return nil, p.busy(ctx, err)
	}
	defer release()
	in, err := load()
	if err != nil {
		return nil, err
	}
	begin := time.Now()
	_, computed := obs.Step(ctx, "compute")
	a, err := p.run(ctx, job{Limits: p.limits, Input: in})
	computed()
	p.seconds.Observe(ctx, time.Since(begin))
	return p.outcome(ctx, a, err, in.Tool != nil)
}

func (p *Pool) count(ctx context.Context, result string, err error) error {
	p.results.Inc(ctx, result)
	return err
}

func (p *Pool) busy(ctx context.Context, err error) error {
	if errors.Is(err, ErrBusy) {
		return p.count(ctx, "busy", err)
	}
	return err
}

// outcome is what the caller gets of the answer of a process.
func (p *Pool) outcome(ctx context.Context, a answer, err error, tool bool) (*Result, error) {
	switch {
	case errors.Is(err, ErrTimeout):
		return nil, p.count(ctx, "timeout", err)
	case errors.Is(err, ErrMemory):
		return nil, p.count(ctx, "memory", err)
	case err != nil:
		return nil, p.count(ctx, "failed", err)
	case len(a.Problems) > 0:
		p.report(ctx, a)
		var list fault.List
		for i := range a.Problems {
			x := &a.Problems[i]
			if i < len(a.German) {
				x = fault.Told(x.Code, x.Place, x.Message, a.German[i])
			}
			list = append(list, x)
		}
		if a.Unopened {
			return nil, p.count(ctx, "refused", &Unopened{list})
		}
		return nil, p.count(ctx, "refused", list)
	case a.Result == nil:
		return nil, p.count(ctx, "failed", fmt.Errorf("the core failed: %s", a.Failure))
	}
	p.report(ctx, a)
	if tool { // the process has checked it, but it is the one that reads foreign files
		if err := a.Result.fits(); err != nil {
			return nil, p.count(ctx, "refused", err)
		}
	}
	p.results.Inc(ctx, "ok")
	return a.Result, nil
}

func (p *Pool) run(ctx context.Context, j job) (answer, error) {
	run, err := p.start(ctx)
	if err != nil {
		return answer{}, err
	}
	defer run.kill()
	run.send(j)
	run.end()
	// what the job itself allows, and some room for names, problems and the format
	a, err := run.receive(p.limits.Result + p.limits.Bytes + (4 << 20))
	if err != nil {
		return a, p.reason(ctx, run, err)
	}
	return a, nil
}

// running is a process that computes.
type running struct {
	ctx      context.Context // ends with the time of a run
	kill     func()          // and waits until it is gone
	send     func(any)
	end      func() // of what is sent
	out      io.LimitedReader
	answers  *gob.Decoder
	exit     error
	state    func() *os.ProcessState
	messages tail
}

func (p *Pool) start(ctx context.Context) (*running, error) {
	r := &running{}
	var cancel func()
	r.ctx, cancel = context.WithTimeout(ctx, p.limits.Timeout)
	name := p.limits.Program
	if name == "" {
		name = itself
	}
	seconds := int(p.limits.Timeout/time.Second) + 1
	cmd := exec.CommandContext(r.ctx, name, Command, strconv.FormatInt(p.limits.Memory, 10), strconv.Itoa(seconds))
	cmd.Env = []string{"GOMAXPROCS=2"} // and nothing else, above all not the password of the database
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	cmd.Stderr = &r.messages
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start a computation: %w", err)
	}
	r.out.R = stdout
	r.answers = gob.NewDecoder(&r.out)
	parts := make(chan any, perAccount+1) // as many as are ever sent, so that sending never waits
	go func() {                           // the process may end before it has read everything; its exit tells more than this error
		to := gob.NewEncoder(stdin)
		for part := range parts {
			_ = to.Encode(part)
		}
		_ = stdin.Close()
	}()
	r.send = func(part any) { parts <- part }
	r.end = sync.OnceFunc(func() { close(parts) })
	r.state = func() *os.ProcessState { return cmd.ProcessState }
	r.kill = sync.OnceFunc(func() {
		cancel()
		r.end()
		r.exit = cmd.Wait()
	})
	return r, nil
}

// receive waits for the next answer.
func (r *running) receive(limit int64) (a answer, err error) {
	r.out.N = limit
	return a, r.answers.Decode(&a)
}

// report writes where a computation broke down. The value of the panic may hold content of a building, the stack does not.
func (p *Pool) report(ctx context.Context, a answer) {
	if a.Stack != "" {
		p.log.ErrorContext(ctx, "panic in a computation", "stack", a.Stack)
	}
}

// reason ends a process that gave no answer and says why.
func (p *Pool) reason(ctx context.Context, r *running, broken error) error {
	r.kill() // nothing more to expect; also ends a process that writes without end
	early := errors.Is(broken, io.EOF) || errors.Is(broken, io.ErrUnexpectedEOF)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(r.ctx.Err(), context.DeadlineExceeded), early && endedBy(r.state(), "CPU time limit exceeded"):
		return ErrTimeout
	case early && endedBy(r.state(), "killed"): // by the kernel, because the container is out of memory
		return ErrMemory
	case r.messages.about("out of memory", "cannot allocate memory", "failed to create new OS thread", "SIGSEGV: segmentation violation\nPC="):
		// the last one is the runtime itself, when it finds no memory at a place where it does not check
		return ErrMemory
	}
	p.log.ErrorContext(ctx, "a computation ended without a result", "result", fmt.Sprint(r.exit), "stack", r.messages.trace())
	return errors.New("a computation ended without a result")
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
	own, leave, err := p.admit(ctx, account)
	if err != nil {
		return nil, err
	}
	free, err := p.wait(ctx, own, nil)
	if err != nil {
		leave()
		return nil, err
	}
	return func() { free(); leave() }, nil
}

// admit gives a call its place in the queue, until it leaves.
func (p *Pool) admit(ctx context.Context, account string) (own *turn, leave func(), err error) {
	young := ctx.Value(newcomer{}) != nil
	p.mu.Lock()
	defer p.mu.Unlock()
	own, ok := p.account[account]
	if !ok {
		if len(p.account) >= p.limits.Workers+p.limits.Queue || young && p.fresh >= cap(p.young)+(p.limits.Queue+1)/2 {
			return nil, nil, ErrBusy
		}
		own = &turn{slot: make(chan struct{}, 1), young: young}
		p.account[account] = own
		if young {
			p.fresh++
		}
	}
	if own.users >= perAccount || own.users > 0 && (p.waiting >= 2*p.limits.Queue || own.young && p.queued >= p.limits.Queue) {
		return nil, nil, ErrBusy
	}
	p.waiting++
	if own.young {
		p.queued++
	}
	own.users++
	return own, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		own.users--
		p.forget(account, own)
	}, nil
}

// allOrNone takes the other places when the first one is taken, or gives it back and puts the one that is not free first,
// to wait for that. It is for the turn of the pictures and that of the account: whoever waited for one with the other in
// hand would hold up the questions of the same account or the pictures of everybody. For a worker a picture waits in line
// with both, like everything else: whoever gave them back each time would never get one on a busy server.
func allOrNone(places []chan struct{}) (taken int) {
	for i := 1; i < len(places); i++ {
		select {
		case places[i] <- struct{}{}:
		default:
			for _, place := range places[:i] {
				<-place
			}
			places[0], places[i] = places[i], places[0]
			return 0
		}
	}
	return len(places)
}

// forget removes the turn of an account that needs none any more. The caller holds the mutex.
func (p *Pool) forget(account string, own *turn) {
	if own.users > 0 || own.held > 0 {
		return
	}
	delete(p.account, account)
	if own.young {
		p.fresh--
	}
}

// wait returns when it is the turn of a call that was admitted, and how to end the turn. A question can be answered while
// it waits; then there is nothing to end.
func (p *Pool) wait(ctx context.Context, own *turn, c *call) (free func(), err error) {
	_, waited := obs.Step(ctx, "wait for a worker")
	defer waited()
	defer func() {
		p.mu.Lock()
		p.waiting--
		if own.young {
			p.queued--
		}
		p.mu.Unlock()
	}()
	var answered, again chan struct{}
	if c != nil {
		answered, again = c.done, c.again
	}
	patience := time.NewTimer(p.limits.Wait)
	defer patience.Stop()
	// first the turn of the account, then that of the newcomers, so that nobody holds a worker while waiting
	places := []chan struct{}{own.slot, p.slots}
	if ctx.Value(newcomer{}) != nil {
		places = []chan struct{}{own.slot, p.young, p.slots}
	}
	if c.isPicture() {
		places = slices.Insert(places, 0, p.pictures)
	}
	taken := 0
	free = func() {
		for _, place := range slices.Backward(places[:taken]) {
			<-place
		}
	}
	for taken < len(places) {
		select {
		case places[taken] <- struct{}{}:
			taken++
			if c.isPicture() && taken == 1 {
				taken = allOrNone(places[:2])
			}
		case <-answered:
			free()
			return nil, nil
		case <-again: // a turn of its own, with all the time a call has for it
			p.mu.Lock()
			c.taken = false
			p.mu.Unlock()
			patience.Reset(p.limits.Wait)
		case <-patience.C:
			if c != nil && p.isTaken(c) {
				continue // the time of the process limits it now
			}
			free()
			return nil, ErrBusy
		case <-ctx.Done():
			free()
			return nil, ctx.Err()
		}
	}
	select {
	case <-answered: // before the turn was free
		free()
		return nil, nil
	default:
		return free, nil
	}
}
