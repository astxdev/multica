package handler

import "testing"

func TestAgentExportMarkdown(t *testing.T) {
	tests := []struct {
		name, description, model, want string
	}{
		{"Astro", "Atende: clientes", "modelo-x", "---\nname: \"Astro\"\ndescription: \"Atende: clientes\"\nmodel: \"modelo-x\"\n---\n\ncorpo"},
		{"Astro", "linha 1\nlinha 2", "", "---\nname: \"Astro\"\ndescription: \"linha 1\\nlinha 2\"\n---\n\ncorpo"},
	}
	for _, tt := range tests {
		if got := agentExportMarkdown(tt.name, tt.description, tt.model, "corpo"); got != tt.want {
			t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
		}
	}
}
