package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTypeAt(t *testing.T) {
	c := connect(t, workspace{})
	src := "<?php\nfunction f(int $x){\n /*é*/ return $x;\n}"
	pos := strings.LastIndex(src, "$x")
	var typ typeResult
	call(t, c, "type_at", map[string]any{"source": src, "offset": pos + 1}, &typ)
	if !typ.Known || typ.Type != "int" || typ.Start != pos || typ.Line != 3 || typ.Column != 15 {
		t.Fatalf("variable: %+v", typ)
	}
	call(t, c, "type_at", map[string]any{"source": src, "offset": strings.Index(src, "é") + 1}, nil)
	call(t, c, "type_at", map[string]any{"source": src, "offset": pos - 1}, nil)
	call(t, c, "type_at", map[string]any{"source": src, "offset": pos, "project": true}, nil)
	var literal typeResult
	call(t, c, "type_at", map[string]any{"source": "<?php echo 'hello';", "offset": 13}, &literal)
	if !literal.Known || literal.Type != "string" {
		t.Fatal(literal)
	}
}

func TestCallGraphAndImpact(t *testing.T) {
	dir := t.TempDir()
	const service = `<?php namespace Shop; class Cart {public function save(): int {return 1;}}`
	const caller = `<?php namespace App;
use Shop\Cart as Basket;
function order(Basket $b){
    $b->save(...);
    $b->save();
    return $b->save();
}
function checkout(Basket $x){order($x);retry($x);}
function retry(Basket $x){checkout($x);}
function deferred(Basket $x){return fn() => $x->save();}
`
	projectFile(t, dir, "cart.php", service)
	projectFile(t, dir, "api.php", caller)
	projectFile(t, dir, "other.php", `<?php namespace Shop; class Another {function save(){} function f(){ $this->save(); }}`)
	c := connect(t, rooted(t, dir))
	target := map[string]any{"path": "cart.php", "offset": strings.Index(service, "save")}
	var sites list[callSite]
	call(t, c, "calls", target, &sites)
	if sites.Total != 2 || sites.Items[0].Line != 5 || sites.Items[1].Line != 6 || sites.Items[0].Caller != `App\order` {
		t.Fatalf("calls: %+v", sites)
	}
	var typ typeResult
	call(t, c, "type_at", map[string]any{"path": "api.php", "offset": sites.Items[1].Start, "project": true}, &typ)
	if !typ.Known || typ.Type != "int" || typ.Receiver != `Shop\Cart` {
		t.Fatalf("return: %+v", typ)
	}
	var outgoing list[callSite]
	call(t, c, "calls", map[string]any{"path": "api.php", "offset": strings.Index(caller, "order"), "direction": "callees", "limit": 1}, &outgoing)
	if outgoing.Total != 2 || len(outgoing.Items) != 1 || outgoing.Items[0] != sites.Items[0] {
		t.Fatalf("outgoing: %+v", outgoing)
	}
	var hits list[affected]
	call(t, c, "impact", target, &hits)
	if hits.Total != 3 || hits.Items[2].Caller != `App\retry` || hits.Items[2].Depth != 3 {
		t.Fatalf("impact: %+v", hits)
	}
	target["depth"] = 1
	call(t, c, "impact", target, &hits)
	if hits.Total != 1 || hits.Items[0].Depth != 1 {
		t.Fatal(hits)
	}
	target["depth"] = 11
	call(t, c, "impact", target, nil)
	call(t, c, "calls", map[string]any{"path": "cart.php", "offset": strings.Index(service, "Cart")}, nil)
	projectFile(t, dir, "api.php", strings.ReplaceAll(caller, "save", "load"))
	delete(target, "depth")
	call(t, c, "calls", target, &sites)
	if sites.Total != 0 {
		t.Fatal("stale call sites", sites)
	}
	projectFile(t, dir, "api.php", caller)
	call(t, c, "impact", target, &hits)
	if hits.Total != 3 {
		t.Fatal(hits)
	}
	if err := os.Remove(filepath.Join(dir, "api.php")); err != nil {
		t.Fatal(err)
	}
	call(t, c, "impact", target, &hits)
	if hits.Total != 0 {
		t.Fatal("deleted file still present", hits)
	}
}
