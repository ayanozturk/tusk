package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadConfigPathMappingsSnakeAndCamelCase(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want map[string]string
	}{
		{
			name: "snake_case",
			yaml: "path: .\npath_mappings:\n  /rg_core: /Volumes/RG-DOCK/rg_core\n",
			want: map[string]string{"/rg_core": "/Volumes/RG-DOCK/rg_core"},
		},
		{
			name: "camelCase",
			yaml: "path: .\npathMappings:\n  /rg_core: /Volumes/RG-DOCK/rg_core\n",
			want: map[string]string{"/rg_core": "/Volumes/RG-DOCK/rg_core"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tusk.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0644); err != nil {
				t.Fatalf("write config: %v", err)
			}
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig failed: %v", err)
			}
			if !reflect.DeepEqual(cfg.PathMappings, tc.want) {
				t.Fatalf("got %#v, want %#v", cfg.PathMappings, tc.want)
			}
		})
	}
}

func TestLoadConfigPathMappingsValidation(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "both_keys",
			yaml:    "path: .\npath_mappings:\n  /a: /b\npathMappings:\n  /c: /d\n",
			wantErr: "both path_mappings and pathMappings",
		},
		{
			name:    "empty_value",
			yaml:    "path: .\npath_mappings:\n  /rg_core: \"\"\n",
			wantErr: "non-empty",
		},
		{
			name:    "empty_key",
			yaml:    "path: .\npath_mappings:\n  \"\": /local\n",
			wantErr: "non-empty",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tusk.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0644); err != nil {
				t.Fatalf("write config: %v", err)
			}
			_, err := LoadConfig(path)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestPrintEffectiveConfigPathMappingsSorted(t *testing.T) {
	cfg := &Config{
		Path: ".",
		PathMappings: map[string]string{
			"/z": "/local/z",
			"/a": "/local/a",
		},
	}
	var buf bytes.Buffer
	PrintEffectiveConfig(&buf, cfg, "tusk.yaml")
	wantSection := "path_mappings:\n  \"/a\": \"/local/a\"\n  \"/z\": \"/local/z\"\n"
	if !strings.Contains(buf.String(), wantSection) {
		t.Fatalf("expected sorted path_mappings section, got:\n%s", buf.String())
	}
}
