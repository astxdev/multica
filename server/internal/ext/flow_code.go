// The JavaScript code node. Scripts are written by users, so they never run
// inside the server: the server starts a copy of its own binary as a sandbox
// process with an empty environment, sends it the script and the data, and
// reads the result. A script that loops forever or eats memory takes down only
// that process. The interpreter (goja) has no file or network access.
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	// sandboxEnv turns a process of this binary into a sandbox. It is the only
	// variable the sandbox receives.
	sandboxEnv = "MULTICA_JS_SANDBOX"

	scriptTimeout    = 3 * time.Second
	sandboxTimeout   = 5 * time.Second // includes starting the process
	sandboxMaxHeap   = 128 << 20
	maxScriptOutput  = 1 << 20
	maxScriptStack   = 500
	errScriptTime    = "o código passou do tempo limite de 3 segundos"
	errScriptMemory  = "o código passou do limite de memória"
	errScriptTooBig  = "o resultado do código é grande demais (limite de 1 MB)"
	errScriptRecurse = "o código fez uma recursão profunda demais"
)

// init, and not a subcommand of the server, so that any binary that runs flows
// (including the test binary) can be its own sandbox.
func init() {
	if os.Getenv(sandboxEnv) == "1" {
		serveSandbox(os.Stdin, os.Stdout)
		os.Exit(0)
	}
}

type sandboxRequest struct {
	Code string         `json:"code"`
	Vars map[string]any `json:"vars"`
}

type sandboxResponse struct {
	Output json.RawMessage `json:"output,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func sandboxCommand(ctx context.Context) *exec.Cmd {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = []string{sandboxEnv + "=1"}
	return cmd
}

// cappedBuffer keeps the first limit bytes and drops the rest.
type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// runJavaScript runs the body of a function with vars as globals and returns
// what it returned, as JSON. Errors are messages for the user, in pt-BR.
func runJavaScript(ctx context.Context, code string, vars map[string]any) (json.RawMessage, error) {
	request, err := json.Marshal(sandboxRequest{Code: code, Vars: vars})
	if err != nil {
		return nil, fmt.Errorf("não foi possível preparar os dados do código: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxTimeout)
	defer cancel()
	cmd := sandboxCommand(ctx)
	stdout := &cappedBuffer{limit: maxScriptOutput + 4096}
	stderr := &cappedBuffer{limit: 4096}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(request), stdout, stderr
	runErr := cmd.Run()

	var response sandboxResponse
	if json.Unmarshal(stdout.Bytes(), &response) != nil {
		switch {
		case ctx.Err() != nil:
			return nil, errors.New(errScriptTime)
		case strings.Contains(stderr.String(), "out of memory") || strings.Contains(fmt.Sprint(runErr), "killed"):
			return nil, errors.New(errScriptMemory)
		}
		return nil, fmt.Errorf("o código não pôde ser executado: %v", runErr)
	}
	if response.Error != "" {
		return nil, errors.New(response.Error)
	}
	return response.Output, nil
}

// serveSandbox is the whole life of a sandbox process: one request, one answer.
func serveSandbox(in io.Reader, out io.Writer) {
	limitSandbox()
	debug.SetMemoryLimit(sandboxMaxHeap)

	// The first answer wins: the memory watchdog can fire while the script is
	// finishing.
	var once sync.Once
	answer := func(r sandboxResponse) {
		once.Do(func() { _ = json.NewEncoder(out).Encode(r) })
	}
	go func() {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for range time.Tick(2 * time.Millisecond) {
			metrics.Read(sample)
			if sample[0].Value.Uint64() > sandboxMaxHeap {
				answer(sandboxResponse{Error: errScriptMemory})
				os.Exit(0)
			}
		}
	}()

	var request sandboxRequest
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		answer(sandboxResponse{Error: "o código não recebeu os dados"})
		return
	}
	output, err := evaluate(request)
	if err != nil {
		answer(sandboxResponse{Error: err.Error()})
		return
	}
	answer(sandboxResponse{Output: output})
}

func evaluate(request sandboxRequest) (json.RawMessage, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxScriptStack)
	timer := time.AfterFunc(scriptTimeout, func() { vm.Interrupt(errScriptTime) })
	defer timer.Stop()

	jsonObject := vm.Get("JSON").ToObject(vm)
	parse, _ := goja.AssertFunction(jsonObject.Get("parse"))
	stringify, _ := goja.AssertFunction(jsonObject.Get("stringify"))
	for name, value := range request.Vars {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		// Parsed inside the interpreter, so the script gets ordinary objects.
		parsed, err := parse(goja.Undefined(), vm.ToValue(string(raw)))
		if err != nil {
			return nil, scriptError(err)
		}
		if err := vm.Set(name, parsed); err != nil {
			return nil, scriptError(err)
		}
	}
	result, err := vm.RunString("(function () {\n" + request.Code + "\n})()")
	if err != nil {
		return nil, scriptError(err)
	}
	text, err := stringify(goja.Undefined(), result)
	if err != nil {
		return nil, scriptError(err)
	}
	if goja.IsUndefined(text) {
		return json.RawMessage("null"), nil
	}
	if len(text.String()) > maxScriptOutput {
		return nil, errors.New(errScriptTooBig)
	}
	return json.RawMessage(text.String()), nil
}

func scriptError(err error) error {
	var interrupted *goja.InterruptedError
	var overflow *goja.StackOverflowError
	switch {
	case errors.As(err, &interrupted):
		return errors.New(errScriptTime)
	case errors.As(err, &overflow):
		return errors.New(errScriptRecurse)
	}
	return fmt.Errorf("erro no código: %s", err)
}
