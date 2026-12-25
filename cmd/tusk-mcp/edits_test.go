package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBatchPreview(t *testing.T) {
	dir := t.TempDir()
	const src = "<?php class Cart {function add(){} function sum(){}}"
	const use = "<?php function buy(Cart $c){$c->add();$c->add();} // café"
	projectFile(t, dir, "a.php", src)
	projectFile(t, dir, "b.php", use)
	projectFile(t, dir, "other.php", "<?php class Other {function add(){}}")
	c := connect(t, rooted(t, dir))
	args := map[string]any{"path": "a.php", "offset": strings.Index(src, "add"), "newName": "append"}
	var got batchResult
	call(t, c, "rename_method", args, &got)
	if len(got.Edits) != 3 || len(got.Files) != 2 || got.Files[1].After.Total != 0 {
		t.Fatalf("%+v", got)
	}
	args["newName"] = "SUM"
	call(t, c, "rename_method", args, nil)
	a := got.Edits[0]

	call(t, c, "validate_edits", map[string]any{"edits": []edit{a}, "checkPaths": []string{"b.php"}}, &got)
	if got.Files[1].After.Total <= got.Files[1].Before.Total {
		t.Fatalf("%+v", got)
	}
	for _, bad := range [][]edit{{a, a}, {{"a.php", 0, 2, "xx", ""}}, {{"b.php", len(use) - 1, len(use) - 1, "", "!"}}, {{"../a.php", 0, 0, "", "!"}}} {
		call(t, c, "validate_edits", map[string]any{"edits": bad}, nil)
	}
	data, err := os.ReadFile(filepath.Join(dir, "a.php"))
	if err != nil || string(data) != src {
		t.Fatal("preview modified disk")
	}
}
