package router

import (
	"fmt"
	"strings"
	"testing"
)

func engine(t testing.TB) *Engine {
	t.Helper()
	e, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDecide(t *testing.T) {
	e := engine(t)
	long := strings.Repeat("filler text ", 5000)
	for name, tc := range map[string]struct {
		in     Input
		tier   Tier
		source Source
		rule   string
	}{
		"translate":              {Input{Prompt: "Translate this to Burmese"}, Small, FromRule, "text-transform"},
		"definition":             {Input{Prompt: "What is Redis?"}, Small, FromRule, "short-definition"},
		"not a definition":       {Input{Prompt: "What is wrong with my lock?"}, Medium, FromDefault, ""},
		"summarize":              {Input{Prompt: "Summarize these notes"}, Medium, FromRule, "writing-and-code"},
		"short but hard":         {Input{Prompt: "Prove it"}, Large, FromRule, "formal-reasoning"},
		"highest tier wins":      {Input{Prompt: "Translate this, then debug the service"}, Large, FromRule, "debugging"},
		"exception":              {Input{Prompt: "Design a logo"}, Medium, FromDefault, ""},
		"quoted text ignored":    {Input{Prompt: `Translate "debug the deadlock"`}, Small, FromRule, "text-transform"},
		"code ignored":           {Input{Prompt: "Convert to JSON:\n```\ndebug: true\n```"}, Small, FromRule, "text-transform"},
		"unclosed code ignored":  {Input{Prompt: "Convert to JSON:\n```\ndebug: true"}, Small, FromRule, "text-transform"},
		"request after long doc": {Input{Prompt: long + "debug this"}, Large, FromRule, "debugging"},
		"unclear":                {Input{Prompt: "Can you help?"}, Medium, FromDefault, ""},
		"empty":                  {Input{}, Medium, FromDefault, ""},
		"other language":         {Input{Prompt: "ဒီဟာကို ကူညီပါ"}, Medium, FromDefault, ""},
		"follow-up inherits":     {Input{Prompt: "yes, do it", History: []string{"Debug the API"}}, Large, FromHistory, "debugging"},
		"easy history is no cut": {Input{Prompt: "and now?", History: []string{"Translate this"}}, Medium, FromDefault, ""},
		"newest match wins":      {Input{Prompt: "ok", History: []string{"Debug the API", "Translate this"}}, Medium, FromDefault, ""},
		"old history ignored":    {Input{Prompt: "ok", History: []string{"Debug the API", "a", "b", "c"}}, Medium, FromDefault, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := e.Decide(tc.in)
			if d.Tier != tc.tier || d.Source != tc.source || d.RuleID != tc.rule || d.Version != "v1" {
				t.Fatalf("got %+v", d)
			}
		})
	}
}

func TestTierPrintsName(t *testing.T) {
	if got := fmt.Sprint(Decision{Tier: Large}.Tier); got != "large" {
		t.Fatalf("got %q, want large", got)
	}
}

func TestCostly(t *testing.T) {
	e := engine(t)
	for prompt, want := range map[string]Decision{
		"Translate this": {Tier: Medium, Source: FromRule, RuleID: "text-transform", Raised: true, Version: "v1"},
		"Can you help?":  {Tier: Large, Source: FromDefault, RuleID: "", Raised: true, Version: "v1"},
		"Debug this":     {Tier: Large, Source: FromRule, RuleID: "debugging", Raised: false, Version: "v1"},
	} {
		if got := e.Decide(Input{Prompt: prompt, Costly: true}); got != want {
			t.Errorf("%q: got %+v, want %+v", prompt, got, want)
		}
	}
}

func TestNewRejectsBadRules(t *testing.T) {
	const head = `{"version":"v","default_tier":"medium","max_scan_bytes":100,"history_turns":1,"rules":[`
	const ok = `{"id":"a","tier":"small","patterns":["x"]}`
	if _, err := New(strings.NewReader(head + ok + `]}`)); err != nil {
		t.Fatalf("valid rules: %v", err)
	}
	for name, in := range map[string]string{
		"no rules":       head + `]}`,
		"repeated id":    head + ok + `,` + ok + `]}`,
		"unknown tier":   head + `{"id":"a","tier":"huge","patterns":["x"]}]}`,
		"missing tier":   head + `{"id":"a","patterns":["x"]}]}`,
		"bad pattern":    head + `{"id":"a","tier":"small","patterns":["("]}]}`,
		"matches all":    head + `{"id":"a","tier":"small","patterns":["x*"]}]}`,
		"misspelled key": head + `{"id":"a","tier":"small","pattern":["x"]}]}`,
		"trailing data":  head + ok + `]} {}`,
	} {
		if _, err := New(strings.NewReader(in)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func FuzzDecide(f *testing.F) {
	e := engine(f)
	f.Add("```")
	f.Add("\xff\"“")
	f.Fuzz(func(t *testing.T, s string) {
		if d := e.Decide(Input{Prompt: s, History: []string{s}}); d.Tier < Small || d.Tier > Large {
			t.Fatalf("invalid tier %d", d.Tier)
		}
	})
}

func BenchmarkDecide(b *testing.B) {
	e := engine(b)
	for name, p := range map[string]string{"short": "Can you help me with this?", "60KB": strings.Repeat("filler text ", 5000)} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				e.Decide(Input{Prompt: p})
			}
		})
	}
}
