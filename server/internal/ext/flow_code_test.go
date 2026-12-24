// Tests for the JavaScript code node: the sandbox process and its limits, and
// against a real Postgres the node inside a flow.
package ext

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func runSample(t *testing.T, code string) (string, error) {
	t.Helper()
	out, err := runJavaScript(context.Background(), code, map[string]any{
		"entrada": map[string]any{"nome": "Ana", "valores": []any{1, 2, 3}},
		"nos":     map[string]any{"a": map[string]any{"saida": map[string]any{"v": "x"}}},
	})
	return string(out), err
}

func TestJavaScriptReadsTheScopeAndReturnsAValue(t *testing.T) {
	out, err := runSample(t, `
		const soma = entrada.valores.reduce((t, v) => t + v, 0);
		return { texto: entrada.nome + " " + nos.a.saida.v, soma };`)
	if err != nil || out != `{"texto":"Ana x","soma":6}` {
		t.Fatalf("%s %v", out, err)
	}
	if out, err := runSample(t, `return entrada.valores.map(v => v * 2)`); err != nil || out != `[2,4,6]` {
		t.Fatalf("%s %v", out, err)
	}
	if out, err := runSample(t, `entrada.nome`); err != nil || out != `null` {
		t.Fatalf("without return the output is empty: %s %v", out, err)
	}
}

func TestJavaScriptErrorsAreReported(t *testing.T) {
	cases := map[string]string{
		`return nada.campo`:            "nada is not defined",
		`throw new Error("sem preço")`: "sem preço",
		`return (`:                     "SyntaxError",
		`function f() { f() } f()`:     "recursão",
		`return "x".repeat(3000000)`:   "grande demais",
	}
	for code, want := range cases {
		if _, err := runSample(t, code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want error containing %q, got %v", code, want, err)
		}
	}
}

func TestJavaScriptHasNoAccessToTheHost(t *testing.T) {
	t.Setenv("DATABASE_URL_SECRET", "segredo")
	for _, name := range []string{"require", "process", "fetch", "XMLHttpRequest", "os"} {
		if out, err := runSample(t, `return typeof `+name); err != nil || out != `"undefined"` {
			t.Errorf("%s must not exist: %s %v", name, out, err)
		}
	}
	if env := sandboxCommand(context.Background()).Env; len(env) != 1 || !strings.HasPrefix(env[0], sandboxEnv+"=") {
		t.Fatalf("the sandbox must not inherit the server environment: %d vars", len(env))
	}
}

func TestJavaScriptIsStoppedByTheLimits(t *testing.T) {
	if _, err := runSample(t, `while (true) {}`); err == nil || !strings.Contains(err.Error(), "tempo") {
		t.Fatalf("endless loop: %v", err)
	}
	if _, err := runSample(t, `const all = []; while (true) { all.push(new ArrayBuffer(16 << 20)) }`); err == nil || !strings.Contains(err.Error(), "memória") {
		t.Fatalf("memory hog: %v", err)
	}
	// One huge allocation must not take the caller down either.
	if _, err := runSample(t, `return "x".repeat(4e9).length`); err == nil {
		t.Fatal("expected a failure")
	}
}

func TestCodeNodeInAFlow(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "lista", Type: NodeCode, Prompt: `return entrada.texto.split("")`},
			{ID: "cada", Type: NodeLoop, Field: "nos.lista.saida", Operator: "parallel"},
			{ID: "maiuscula", Type: NodeCode, Prompt: `return { letra: item.toUpperCase(), n: indice, tpl: "{{x}}" }`},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.cada.saida.itens.2.letra}}{{nos.cada.saida.itens.2.n}}"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "lista"}, {Source: "lista", Target: "cada"},
			{Source: "cada", Target: "maiuscula", Handle: "item"}, {Source: "cada", Target: "fim", Handle: "done"},
		},
	}
	if err := graph.Validate(); err != nil {
		t.Fatal(err)
	}
	empty := FlowGraph{Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, {ID: "c", Type: NodeCode}, {ID: "fim", Type: NodeOutput}},
		Edges: []FlowEdge{{Source: "inicio", Target: "c"}, {Source: "c", Target: "fim"}}}
	if err := empty.Validate(); err == nil || !strings.Contains(err.Error(), "código") {
		t.Fatalf("empty code: %v", err)
	}

	h := loopHarness{newParallelHarness(t, graph)}
	h.tick(8)
	status, _, _ := h.state()
	if status != "completed" {
		t.Fatalf("got %s %q", status, h.output("error"))
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(h.output("output::text")), &out)
	if out["texto"] != "C3" {
		t.Fatalf("output: %v", out)
	}
}
