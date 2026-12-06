package derive

import (
	"encoding/json"
	"strings"
	"testing"
)

// doc is a networkd document of kind called name, with spec in JSON, its numbers exact.
func doc(t testing.TB, kind, name, spec string) any {
	t.Helper()
	return withSpec(t, "networkd.chalkos.dev/v1alpha1", kind, name, spec)
}

// routerDoc is a document of a router kind called name, with spec in JSON, its numbers exact.
func routerDoc(t testing.TB, kind, name, spec string) any {
	t.Helper()
	return withSpec(t, Group+"/v1alpha1", kind, name, spec)
}

func withSpec(t testing.TB, apiVersion, kind, name, spec string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(spec))
	dec.UseNumber()
	var s any
	if err := dec.Decode(&s); err != nil {
		t.Fatal(err)
	}
	return map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": name}, "spec": s}
}

// inputOf is a renderer's input of the documents by kind.
func inputOf(docs map[string][]any) Input {
	return Input{Documents: docs}
}

// refusedOrGuarded wants Build to fail on docs with an error that holds want: a refusal as chalkd
// reports it, or a guard's internal error, which starts with "internal error: ".
func refusedOrGuarded(t *testing.T, docs map[string][]any, want string) {
	t.Helper()
	if _, err := Build(inputOf(docs)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}
