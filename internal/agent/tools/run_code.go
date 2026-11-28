package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/dop251/goja"

	"github.com/jpatters/home-calendar/internal/agent"
)

const (
	// runCodeTimeout bounds a program, lookups included.
	runCodeTimeout = 5 * time.Second
	// maxCodeResult bounds what a program returns to the model.
	maxCodeResult = 16 << 10
	// maxCodeLookups bounds the lookups one program makes, as some reach
	// other machines.
	maxCodeLookups = 20
	// maxLookupArgs bounds the arguments code passes a lookup.
	maxLookupArgs = 4 << 10
	// maxSandboxLine bounds a line from the sandbox: a result at its limit
	// with every character escaped, or a lookup's arguments.
	maxSandboxLine = 6*maxCodeResult + 1<<10
	// sandboxMemory is the memory a program may use before its sandbox
	// stops; it is checked every few milliseconds, so it can be overshot.
	sandboxMemory = 256 << 20
	// sandboxEnv marks a process started as run_code's sandbox.
	sandboxEnv = "HOME_CALENDAR_RUN_CODE_SANDBOX"
	// exitTooMuchMemory is the sandbox's exit code when a program used too
	// much memory.
	exitTooMuchMemory = 3
)

// RunCode is a tool that runs JavaScript the model writes, so the model can
// combine or sift several lookups in one call. The code runs in a separate
// sandbox process, in an interpreter where the only functions beyond the
// language's own are lookups; the lookups themselves run here. Code that runs
// past timeout or uses too much memory is stopped without harming the server.
//
// The sandbox is this program started again, so every program using RunCode
// must call ServeSandboxIfAsked first thing in main.
func RunCode(lookups []agent.Tool, timeout time.Duration) agent.Tool {
	return tool[runCodeArgs]{
		name:        "run_code",
		description: runCodeDescription(lookups),
		schema:      object(map[string]any{"code": prop("string", "The body of an async JavaScript function; its return value is the result.")}),
		fn: func(ctx context.Context, a runCodeArgs) (any, error) {
			return runCode(ctx, lookups, timeout, a.Code)
		},
	}
}

type runCodeArgs struct {
	Code string `json:"code"`
}

func runCodeDescription(lookups []agent.Tool) string {
	var b strings.Builder
	b.WriteString("Run JavaScript to combine, filter or count the results of several lookups in one step, such as finding the next practice across a month of events or which lights are on. ")
	b.WriteString("Write the body of an async function and return the answer, kept small. Each lookup is a function taking its arguments object and returning its result:")
	for _, l := range lookups {
		schema, _ := json.Marshal(l.Schema())
		fmt.Fprintf(&b, "\n- %s(args): %s Arguments: %s", l.Name(), l.Description(), schema)
	}
	b.WriteString("\nThere is nothing else: no network, files, timers or console, and nothing that changes anything. A failed lookup throws.")
	return b.String()
}

// The sandbox and the server talk in JSON lines: the server sends a job, the
// sandbox asks for lookups and is answered, then reports what the code did.
type sandboxJob struct {
	Code      string   `json:"code"`
	Lookups   []string `json:"lookups"`
	TimeoutMS int64    `json:"timeout_ms"`
}

type sandboxMessage struct {
	Lookup string          `json:"lookup,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	Done   bool            `json:"done,omitempty"`
	JSON   string          `json:"json,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type lookupReply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// errNoSandbox reports a program that can't start the sandbox: one that
// doesn't call ServeSandboxIfAsked, whose copy would run as the whole program
// instead, or the sandbox itself.
var errNoSandbox = errors.New("run_code isn't available here")

// sandboxReady is set by ServeSandboxIfAsked returning, which shows a copy
// of this program would serve as the sandbox.
var sandboxReady bool

func runCode(ctx context.Context, lookups []agent.Tool, timeout time.Duration, code string) (json.RawMessage, error) {
	if !sandboxReady {
		return nil, errNoSandbox
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("the code was stopped: %w", ctx.Err())
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("the code can't run here: %w", err)
	}
	// The sandbox stops its own code at timeout; this is in case it can't.
	killCtx, cancel := context.WithTimeout(ctx, timeout+time.Second)
	defer cancel()
	cmd := exec.CommandContext(killCtx, exe)
	cmd.Env = []string{sandboxEnv + "=1"}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4 << 10}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the code can't run here: %w", err)
	}
	res, talkErr := talkToSandbox(killCtx, in, out, lookups, timeout, code)
	// Once its answer is in, or the talk has gone wrong, the sandbox has
	// nothing more to do.
	cmd.Process.Kill()
	waitErr := cmd.Wait()
	switch {
	case talkErr == nil:
		return res, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("the code was stopped: %w", ctx.Err())
	case killCtx.Err() != nil:
		return nil, fmt.Errorf("the code ran too long (the limit is %s)", timeout)
	}
	if usedTooMuchMemory(waitErr, stderr.String(), errors.Is(talkErr, errSandboxGone)) {
		return nil, fmt.Errorf("the code used too much memory (the limit is %d MB)", sandboxMemory>>20)
	}
	return nil, talkErr
}

// errSandboxGone is the sandbox ending without an answer.
var errSandboxGone = errors.New("the code crashed")

// usedTooMuchMemory reports whether the sandbox's end was its program using
// too much memory: its watchdog's exit, the Go runtime giving up, or, when it
// was already gone before being killed here, the system killing it.
func usedTooMuchMemory(waitErr error, stderr string, gone bool) bool {
	var exit *exec.ExitError
	if !errors.As(waitErr, &exit) {
		return false
	}
	if exit.ExitCode() == exitTooMuchMemory {
		return true
	}
	for _, fatal := range []string{"out of memory", "stack overflow", "goroutine stack exceeds"} {
		if strings.Contains(stderr, fatal) {
			return true
		}
	}
	ws, ok := exit.Sys().(syscall.WaitStatus)
	return gone && ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

func talkToSandbox(ctx context.Context, in interface{ Write([]byte) (int, error) }, out interface{ Read([]byte) (int, error) }, lookups []agent.Tool, timeout time.Duration, code string) (json.RawMessage, error) {
	byName := map[string]agent.Tool{}
	names := make([]string, len(lookups))
	for i, l := range lookups {
		byName[l.Name()], names[i] = l, l.Name()
	}
	enc := json.NewEncoder(in)
	if err := enc.Encode(sandboxJob{Code: code, Lookups: names, TimeoutMS: timeout.Milliseconds()}); err != nil {
		return nil, fmt.Errorf("the code crashed: %w", err)
	}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, maxSandboxLine)
	calls := 0
	for lines.Scan() {
		var m sandboxMessage
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			return nil, fmt.Errorf("the code crashed: %w", err)
		}
		if m.Done {
			if m.Error != "" {
				return nil, errors.New(m.Error)
			}
			if len(m.JSON) > maxCodeResult {
				return nil, tooLarge(len(m.JSON))
			}
			if !json.Valid([]byte(m.JSON)) {
				return nil, errors.New("the result isn't JSON")
			}
			return json.RawMessage(m.JSON), nil
		}
		if calls++; calls > maxCodeLookups {
			return nil, fmt.Errorf("the code made too many lookups (the limit is %d per run)", maxCodeLookups)
		}
		var reply lookupReply
		l, ok := byName[m.Lookup]
		switch {
		case !ok:
			reply.Error = fmt.Sprintf("there is no lookup named %q", m.Lookup)
		default:
			res, err := l.Call(ctx, m.Args)
			if err == nil {
				reply.Result, err = json.Marshal(res)
			}
			if err != nil {
				reply.Error = err.Error()
			}
		}
		if err := enc.Encode(reply); err != nil {
			return nil, fmt.Errorf("the code crashed: %w", err)
		}
	}
	if errors.Is(lines.Err(), bufio.ErrTooLong) {
		return nil, tooLarge(-1)
	}
	return nil, errSandboxGone
}

func tooLarge(n int) error {
	if n < 0 {
		return fmt.Errorf("the result is too large (the limit is %d bytes); return less", maxCodeResult)
	}
	return fmt.Errorf("the result is too large (%d bytes, the limit is %d); return less", n, maxCodeResult)
}

// limitedWriter keeps the first n bytes written to it.
type limitedWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		l.w.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// ServeSandboxIfAsked turns this process into a run_code sandbox, which runs
// one program and exits, when it was started as one; otherwise it returns at
// once.
func ServeSandboxIfAsked() {
	if os.Getenv(sandboxEnv) != "1" {
		sandboxReady = true
		return
	}
	fmt.Fprintln(os.Stderr, "serving as run_code's sandbox (started with "+sandboxEnv+"=1)")
	debug.SetMemoryLimit(sandboxMemory)
	// A Go stack overflow is then a fatal error well before the memory limit
	// would be checked.
	debug.SetMaxStack(64 << 20)
	go watchMemory()
	serveSandbox(os.Stdin, os.Stdout)
	os.Exit(0)
}

// watchMemory ends the sandbox once its program uses too much memory. It runs
// beside the interpreter, so it stops even code stuck in one long built-in
// call, which the interpreter can't interrupt.
func watchMemory() {
	var m runtime.MemStats
	for range time.Tick(10 * time.Millisecond) {
		runtime.ReadMemStats(&m)
		if m.HeapAlloc+m.StackInuse > sandboxMemory {
			os.Exit(exitTooMuchMemory)
		}
	}
}

// codeWrapper runs the model's code as an async function body and settles
// with a record of plain strings, whatever the code returns or throws.
const codeWrapper = `(async function () {
%s
})().then(
	r => { const s = JSON.stringify(r); return {ok: true, json: s === undefined ? "null" : s}; },
).catch(e => {
	let m;
	try { m = e instanceof Error ? String(e.message) : String(e); } catch (_) { m = undefined; }
	return {ok: false, error: typeof m === "string" ? m : "the code threw a value that can't be described"};
})`

func serveSandbox(in *os.File, out *os.File) {
	dec := json.NewDecoder(in)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	var job sandboxJob
	if err := dec.Decode(&job); err != nil {
		return
	}
	done := sandboxMessage{Done: true}
	done.JSON, done.Error = runInterpreter(job, dec, enc)
	enc.Encode(done)
}

// runInterpreter runs job's code, asking the server for each lookup, and
// returns the result's JSON or what went wrong.
func runInterpreter(job sandboxJob, dec *json.Decoder, enc *json.Encoder) (result, failure string) {
	timeout := time.Duration(job.TimeoutMS) * time.Millisecond
	vm := goja.New()
	timer := time.AfterFunc(timeout, func() { vm.Interrupt(fmt.Sprintf("the code ran too long (the limit is %s)", timeout)) })
	defer timer.Stop()
	// The code is untrusted: anything it makes go wrong inside the
	// interpreter is its failure to report.
	defer func() {
		if r := recover(); r != nil {
			result, failure = "", fmt.Sprintf("the code failed: %v", r)
		}
	}()
	parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
	for _, name := range job.Lookups {
		vm.Set(name, lookupFunc(vm, parse, dec, enc, name))
	}
	v, err := vm.RunString(fmt.Sprintf(codeWrapper, job.Code))
	if err != nil {
		return "", err.Error()
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok {
		return "", "the code didn't run as a function body"
	}
	if p.State() != goja.PromiseStateFulfilled {
		return "", "the code never finished"
	}
	res := p.Result().ToObject(vm)
	if res.Get("ok").ToBoolean() {
		return res.Get("json").String(), ""
	}
	return "", "the code failed: " + res.Get("error").String()
}

// lookupFunc exposes the named lookup to code: it takes an optional
// arguments object, asks the server to run the lookup and returns its result
// parsed into the interpreter's own values, or throws its failure.
func lookupFunc(vm *goja.Runtime, parse goja.Callable, dec *json.Decoder, enc *json.Encoder, name string) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		args := json.RawMessage("{}")
		if a := call.Argument(0); !goja.IsUndefined(a) && !goja.IsNull(a) {
			b, err := json.Marshal(a.Export())
			if err != nil {
				panic(vm.NewTypeError("%s: arguments aren't JSON: %v", name, err))
			}
			if len(b) > maxLookupArgs {
				panic(vm.NewTypeError("%s: arguments are too large (%d bytes, the limit is %d)", name, len(b), maxLookupArgs))
			}
			args = b
		}
		var reply lookupReply
		if err := enc.Encode(sandboxMessage{Lookup: name, Args: args}); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := dec.Decode(&reply); err != nil {
			panic(vm.NewGoError(err))
		}
		if reply.Error != "" {
			panic(vm.NewGoError(errors.New(reply.Error)))
		}
		v, err := parse(goja.Undefined(), vm.ToValue(string(reply.Result)))
		if err != nil {
			panic(err)
		}
		return v
	}
}
