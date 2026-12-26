package analyse

import (
	"strings"
	"testing"
	"unsafe"
)

func TestProjectIndexInternsRepeatedStrings(t *testing.T) {
	idx := newProjectIndex()

	// Construct heap-distinct identical strings so backing pointers would differ without interning.
	retA := strings.Repeat("str", 1) + "ing"
	retB := strings.Repeat("s", 1) + "tring"
	if unsafe.StringData(retA) == unsafe.StringData(retB) {
		t.Skip("compiler folded test strings")
	}

	idx.addMethod("App\\Service", ResolvedMethod{
		Name:       "first",
		ReturnType: retA,
		Visibility: strings.Repeat("pub", 1) + "lic",
		Params:     []ResolvedParam{{Name: "id", Type: retA}},
	})
	idx.addMethod("App\\Service", ResolvedMethod{
		Name:       "second",
		ReturnType: retB,
		Visibility: strings.Repeat("p", 1) + "ublic",
		Params:     []ResolvedParam{{Name: "id", Type: retB}},
	})

	m1 := idx.Methods[indexKey("App\\Service")]["first"]
	m2 := idx.Methods[indexKey("App\\Service")]["second"]
	if unsafe.StringData(m1.ReturnType) != unsafe.StringData(m2.ReturnType) {
		t.Fatalf("expected interned ReturnType to share backing pointer")
	}
	if unsafe.StringData(m1.Visibility) != unsafe.StringData(m2.Visibility) {
		t.Fatalf("expected interned Visibility to share backing pointer")
	}
	if unsafe.StringData(m1.Params[0].Type) != unsafe.StringData(m2.Params[0].Type) {
		t.Fatalf("expected interned Param.Type to share backing pointer")
	}
}
