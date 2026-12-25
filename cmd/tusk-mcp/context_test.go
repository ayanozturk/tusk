package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestContextTool(t *testing.T) {
	dir := t.TempDir()
	const service = `<?php namespace Shop; class Cart {function save(): int {return $this->count();} function count(): int {return 2;}}`
	const caller = `<?php namespace App; use Shop\Cart as Basket;
 function buy(Basket $c){return $c->save();}
 function retry(Basket $c){return $c->save();}`
	projectFile(t, dir, "service.php", service)
	projectFile(t, dir, "buy.php", caller)
	c := connect(t, rooted(t, dir))
	args := map[string]any{"path": "buy.php", "offset": strings.Index(caller, "save"), "limit": 1}
	var got contextResult
	call(t, c, "context", args, &got)
	if got.Symbol.Resolved != `Shop\Cart::save` || got.Definitions.Total != 1 || got.References.Total != 2 || got.Callers.Total != 2 || got.Callees.Total != 1 || got.ReturnType != "int" || got.Type.Type != "int" || !got.Truncated {
		t.Fatalf("%+v", got)
	}
	for name, section := range map[string]list[location]{"definition": got.Definitions, "references": got.References} {
		var want list[location]
		call(t, c, name, args, &want)
		if !reflect.DeepEqual(want, section) {
			t.Fatal(name, want, section)
		}
	}
	for direction, section := range map[string]list[callSite]{"callers": got.Callers, "callees": got.Callees} {
		args["direction"] = direction
		var want list[callSite]
		call(t, c, "calls", args, &want)
		if !reflect.DeepEqual(want, section) {
			t.Fatal(direction, want, section)
		}
	}
	delete(args, "direction")
	projectFile(t, dir, "service.php", strings.Replace(service, "save", "store", 1))
	var after contextResult
	call(t, c, "context", args, &after)
	if after.Definitions.Total != 0 || after.Callees.Total != 0 || after.Diagnostics.Total == 0 {
		t.Fatalf("stale: %+v", after)
	}
	args["limit"] = 11
	call(t, c, "context", args, nil)
	delete(args, "limit")
	args["offset"] = -1
	call(t, c, "context", args, nil)
	args["path"] = "../buy.php"
	args["offset"] = 0
	call(t, c, "context", args, nil)
}
func TestContextBytes(t *testing.T) {
	var out contextResult
	for range 10 {
		out.Diagnostics.Items = append(out.Diagnostics.Items, finding{Message: strings.Repeat("&", 1024)})
	}
	out.Diagnostics.Total = 10
	got, err := out.bounded()
	data, _ := json.Marshal(got)
	if err != nil || len(data) > maxContextBytes || !got.Truncated || got.Diagnostics.Total != 10 || len(got.Diagnostics.Items) == 0 {
		t.Fatal(len(data), err)
	}
}
