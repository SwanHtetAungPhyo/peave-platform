package complexity_agent

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"peave.ai.llm.gateway/internal/services/router"
)

type fakeLLM struct {
	reply string
	err   error
	got   string
}

func (f *fakeLLM) Name() string                     { return "fake" }
func (f *fakeLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (f *fakeLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				f.got += p.Text
			}
		}
		if f.err != nil {
			yield(nil, f.err)
			return
		}
		yield(&model.LLMResponse{Content: genai.NewContentFromText(f.reply, genai.RoleModel), TurnComplete: true}, nil)
	}
}

func TestClassify(t *testing.T) {
	llm := &fakeLLM{reply: `{"tier":"large","confidence":0.9}`}
	a, err := New(llm)
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Classify(context.Background(), router.Input{System: "sys-text", History: []string{"hist-text"}, Prompt: "prompt-text"})
	if err != nil || got != (router.Classification{Tier: router.Large, Confidence: 0.9}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, want := range []string{"sys-text", "hist-text", "prompt-text"} {
		if !strings.Contains(llm.got, want) {
			t.Errorf("model did not receive %q: %s", want, llm.got)
		}
	}
}

func TestClassifyErrors(t *testing.T) {
	for name, llm := range map[string]*fakeLLM{
		"model error":    {err: errors.New("down")},
		"not JSON":       {reply: "large"},
		"unknown tier":   {reply: `{"tier":"huge","confidence":1}`},
		"no tier":        {reply: `{"confidence":1}`},
		"no confidence":  {reply: `{"tier":"small"}`},
		"bad confidence": {reply: `{"tier":"small","confidence":7}`},
	} {
		a, err := New(llm)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := a.Classify(context.Background(), router.Input{Prompt: "hi"}); err == nil {
			t.Errorf("%s: want an error, got %+v", name, got)
		}
	}
}

func TestEncodeBoundsInput(t *testing.T) {
	long := strings.Repeat("က", 10000)
	s, err := encode(router.Input{System: long, Prompt: long, History: []string{"oldest", long, long, long}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s) > 6*maxFieldBytes || !utf8.ValidString(s) || !json.Valid([]byte(s)) || strings.Contains(s, "oldest") || strings.Contains(s, "�") {
		t.Fatalf("input not bounded cleanly: %d bytes", len(s))
	}
}
