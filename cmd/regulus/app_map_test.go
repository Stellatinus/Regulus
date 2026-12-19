package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/apps"
)

func TestAppMapSharedFixtures(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "apps", "testdata", "compose-fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name     string `json:"name"`
		Compose  string `json:"compose"`
		Env      string `json:"env"`
		Expected struct {
			Components []apps.Component `json:"components"`
			Fields     []apps.Field     `json:"fields"`
			Notes      []apps.Note      `json:"notes"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fx := range fixtures {
		t.Run(fx.Name, func(t *testing.T) {
			dir := t.TempDir()
			composeFile := filepath.Join(dir, "compose.yml")
			if err := os.WriteFile(composeFile, []byte(fx.Compose), 0o644); err != nil {
				t.Fatal(err)
			}
			args := []string{composeFile}
			if fx.Env != "" {
				envFile := filepath.Join(dir, ".env.example")
				if err := os.WriteFile(envFile, []byte(fx.Env), 0o644); err != nil {
					t.Fatal(err)
				}
				args = []string{"--env", envFile, composeFile}
			}
			var out, errb bytes.Buffer
			if code := appMapCmd(args, strings.NewReader(""), &out, &errb); code != 0 {
				t.Fatalf("code=%d err=%q out=%q", code, errb.String(), out.String())
			}
			var res appMapResult
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if !res.OK || res.Refusals == nil || res.Questions == nil {
				t.Fatalf("unexpected result: %+v", res)
			}
			if len(res.Components) != len(fx.Expected.Components) {
				t.Fatalf("components=%d want=%d", len(res.Components), len(fx.Expected.Components))
			}
			if len(res.Fields) != len(fx.Expected.Fields) {
				t.Fatalf("fields=%d want=%d", len(res.Fields), len(fx.Expected.Fields))
			}
			if len(res.Notes) != len(fx.Expected.Notes) {
				t.Fatalf("notes=%d want=%d", len(res.Notes), len(fx.Expected.Notes))
			}
		})
	}
}

func TestAppMapStdinAndQuestions(t *testing.T) {
	compose := "services:\n  worker:\n    build: ./worker\n"
	var out, errb bytes.Buffer
	if code := appMapCmd([]string{"-"}, strings.NewReader(compose), &out, &errb); code != 0 {
		t.Fatalf("code=%d err=%q", code, errb.String())
	}
	var res appMapResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Path != "-" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(res.Questions) != 1 || res.Questions[0].Code != "required_image" || res.Questions[0].Service != "worker" {
		t.Fatalf("expected required_image question, got %+v", res.Questions)
	}
}

func TestAppMapUsageAndInvalidCompose(t *testing.T) {
	var out, errb bytes.Buffer
	if code := appMapCmd(nil, strings.NewReader(""), &out, &errb); code != 2 {
		t.Fatalf("no arg: code=%d", code)
	}
	out.Reset()
	errb.Reset()
	if code := appMapCmd([]string{"-"}, strings.NewReader("services: ["), &out, &errb); code != 1 {
		t.Fatalf("bad yaml: code=%d", code)
	}
	var res appMapResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Error == "" {
		t.Fatalf("expected error in JSON, got %+v", res)
	}
}
