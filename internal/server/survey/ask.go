package survey

import (
	"context"
	"encoding/gob"
	"errors"
	"io"
	"runtime/debug"
	"slices"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/obs"
)

// An AI asks several things about a building at once. Loading the building and deriving its geometry takes most of the
// time, so calls of one account that wait for the same version share a process: it opens the version once and answers one
// call after the other. Nothing is kept: when no call is left, the process ends.
//
// What holds for a call by itself holds here too:
//   - Calls share only what the turn of their account holds, so no other account can come across it.
//   - Every call brings its own check of rights, which runs once its answer is there and before anybody gets it.
//   - A process has the time and the memory of one run. When it ends early, the call it was answering runs again by itself,
//     unless it was the first: that one had the process as if it were alone.
//
// Pictures of a building take the longest and are the least urgent. They share a process only with each other, a few at a
// time and only while the account asks nothing else, and there is one such process at most, whoever asks. So with two workers or more one is always free of them.

// shared are the tools that only look at the state of a building, so one state serves many of them. Whoever adds one adds
// a case to TestSharedToolsLeaveTheState.
var shared = []string{ToolStatus, ToolCheck, ToolNext, ToolRead, ToolQuantities, ToolTodo, ToolBoards, ToolDig, ToolLines, ToolPlanned, ToolHeat, ToolRadio, ToolShow}

// picturesTogether is how many pictures one process makes, before somebody else has a turn.
const picturesTogether = 3

// one answer of a tool that only reads, see fits, with room for problems and the format
const maxReply = maxDocument + 2*maxPicture + maxAnswer + (1 << 20)

// Question is a tool that reads one version of a building and changes nothing.
type Question struct {
	// About names the files. Two questions of an account with the same name must mean the same files, read with the same rights.
	About string
	Tool  Tool
	// Files loads them when it is their turn, for this question and those that wait with it.
	Files func() (map[string][]byte, error)
	// Allowed says whether whoever asks may still read them. It is asked after the answer has been computed.
	Allowed func() error
}

// call is a question in the queue. The mutex of the pool protects what is not a channel; result and err are written
// before done is closed and read after.
type call struct {
	Question
	ctx    context.Context
	done   chan struct{}
	result *Result
	err    error
	again  chan struct{} // it has to run by itself
	taken  bool          // by a process; then its patience does not count
	alone  bool
	gone   bool // nobody waits for the answer any more
}

// Ask answers a question on behalf of an account, together with others about the same files if there are any.
func (p *Pool) Ask(ctx context.Context, account string, q Question) (*Result, error) {
	var result *Result
	var err error
	if slices.Contains(shared, q.Tool.Name) {
		result, err = p.askShared(ctx, account, q)
	} else {
		result, err = p.DeriveFrom(ctx, account, func() (in Input, err error) {
			in.Tool = &q.Tool
			in.Files, err = q.Files()
			return in, err
		})
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, ErrBusy) {
		return nil, err
	}
	// an error may quote the building as well
	if err := q.Allowed(); err != nil {
		return nil, err
	}
	return result, err
}

func (p *Pool) askShared(ctx context.Context, account string, q Question) (*Result, error) {
	own, leave, err := p.admit(ctx, account)
	if err != nil {
		return nil, p.busy(ctx, err)
	}
	defer leave()
	c := &call{Question: q, ctx: ctx, done: make(chan struct{}), again: make(chan struct{}, 1)}
	p.mu.Lock()
	own.calls = append(own.calls, c)
	p.mu.Unlock()
	free, err := p.wait(ctx, own, c)
	if err != nil {
		p.leaves(own, c)
		return nil, p.busy(ctx, err)
	}
	if free != nil { // it is its turn, and no process has answered it
		p.mu.Lock()
		own.calls = slices.DeleteFunc(own.calls, func(other *call) bool { return other == c })
		c.taken = true
		own.held++
		p.mu.Unlock()
		// It may go on after this call has its answer or was given up, so it does not run here.
		go func() {
			defer func() {
				free()
				p.mu.Lock()
				defer p.mu.Unlock()
				own.held--
				p.forget(account, own)
			}()
			p.serve(own, c)
		}()
	}
	select {
	case <-c.done:
		return c.result, c.err
	case <-ctx.Done():
		p.leaves(own, c)
		return nil, ctx.Err()
	}
}

// leaves takes back a call that nobody waits for any more, and ends the process if it works for nobody else.
func (p *Pool) leaves(own *turn, c *call) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c.gone = true
	own.calls = slices.DeleteFunc(own.calls, func(other *call) bool { return other == c })
	if now := own.current; now != nil && now.gone && (now.alone || !slices.ContainsFunc(own.calls, now.with)) {
		own.stop()
	}
}

// isPicture tells the calls that wait for the turn of the pictures. Nil is a change, which is none.
func (c *call) isPicture() bool { return c != nil && c.Tool.Name == ToolShow }

// with says whether another call can be answered by the same process.
func (c *call) with(other *call) bool {
	return !other.alone && other.About == c.About && other.isPicture() == c.isPicture()
}

// next takes the call that has waited longest for the files of the one before.
func (p *Pool) next(own *turn, before *call) *call {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(own.calls, before.with)
	if before.isPicture() && slices.ContainsFunc(own.calls, func(c *call) bool { return !c.isPicture() }) {
		i = -1 // whoever only has a question does not wait for the next picture
	}
	if i < 0 {
		own.current = nil
		return nil
	}
	c := own.calls[i]
	own.calls = slices.Delete(own.calls, i, i+1)
	c.taken, own.current = true, c
	return c
}

// serve answers a call and those that wait for the same files, in one process. It holds the turn of the account and a worker.
func (p *Pool) serve(own *turn, c *call) {
	ctx, stop := context.WithCancel(context.WithoutCancel(c.ctx))
	defer stop()
	defer func() {
		p.mu.Lock()
		own.current, own.stop = nil, nil
		p.mu.Unlock()
	}()
	finish := func(result *Result, err error) {
		c.result, c.err = result, err
		close(c.done)
		c = nil
	}
	defer func() { // outside of the handlers nothing else catches it
		if recover() != nil {
			p.log.ErrorContext(ctx, "panic", "stack", string(debug.Stack())) // the value may hold content of a building
			if c != nil {
				finish(nil, errors.New("panic"))
			}
		}
	}()
	p.mu.Lock()
	own.current, own.stop = c, stop
	if c.gone { // since it got its turn; whoever waits with it takes the next one
		stop()
	}
	p.mu.Unlock()

	files, err := c.Files() // with the rights and the patience of this call, so its failure is not that of the others
	if err != nil {
		finish(nil, err)
		return
	}
	first := time.Now()
	run, err := p.start(ctx)
	if err != nil {
		finish(nil, p.count(c.ctx, "failed", err))
		return
	}
	defer run.kill() // it holds nothing that is still needed
	run.send(job{Limits: p.limits, Input: Input{Files: files}, Several: true})
	for served := 1; c != nil; served++ {
		begin := time.Now()
		_, computed := obs.Step(c.ctx, "compute")
		run.send(c.Tool)
		a, err := run.receive(maxReply)
		if err != nil {
			err = p.reason(ctx, run, err)
		}
		computed()
		if err != nil && served > 1 {
			p.repeat(c)
			c = nil
			return
		}
		p.seconds.Observe(c.ctx, time.Since(begin))
		before := c
		finish(p.outcome(c.ctx, a, err, true))
		// No longer than one run may take, and nobody asks on and on: others wait for the worker. In the last quarter of the
		// time an answer could be cut off.
		if err != nil || before.alone || served == perAccount || before.isPicture() && served == picturesTogether || time.Since(first) > p.limits.Timeout/4*3 {
			return
		}
		c = p.next(own, before)
	}
}

// isTaken says whether a process has a call, or had it and has given it back a moment ago.
func (p *Pool) isTaken(c *call) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return c.taken
}

// repeat lets a call wait for its turn again and run by itself, because the process ended that had answered others before.
func (p *Pool) repeat(c *call) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c.alone = true
	c.again <- struct{}{}
}

// answerAll is the other side, in the process: it opens the files once and answers each tool that comes in.
func (j *job) answerAll(ctx context.Context, in *gob.Decoder, out *gob.Encoder) error {
	files, _, broken := j.files()
	var now *state
	for {
		var t Tool
		if err := in.Decode(&t); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		one := &job{Limits: j.Limits, Input: Input{Files: files, Tool: &t}}
		if broken == nil && now == nil {
			now, broken = one.open(ctx, files)
		}
		result, err := (*Result)(nil), broken
		if err == nil {
			if result, err = one.use(ctx, now.in(t.Language)); err == nil {
				err = result.fits()
			}
		}
		if err := out.Encode(one.answer(result, err)); err != nil {
			return err
		}
	}
}
