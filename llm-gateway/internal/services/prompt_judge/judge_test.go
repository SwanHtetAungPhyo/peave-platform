package prompt_judge

import (
	"context"
	"iter"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type fakeLLM struct{ reply string }

func (f fakeLLM) Name() string                     { return "fake" }
func (f fakeLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (f fakeLLM) GenerateContent(context.Context, *model.LLMRequest, bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		yield(&model.LLMResponse{Content: genai.NewContentFromText(f.reply, genai.RoleModel), TurnComplete: true}, nil)
	}
}

// Runs the real ADK runner, which rejects agents it cannot use as a root agent.
func TestClassify(t *testing.T) {
	for reply, want := range map[string]Verdict{
		`{"malicious":true,"category":"jailbreak_persona","confidence":0.9,"reason":"r"}`: {Malicious: true, Category: "jailbreak_persona", Confidence: 0.9, Reason: "r"},
		`{"malicious":false,"category":"none","confidence":1,"reason":"r"}`:               {Category: "none", Confidence: 1, Reason: "r"},
	} {
		j, err := New(fakeLLM{reply})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := j.Classify(context.Background(), "hi"); err != nil || got != want {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestUnreadableVerdictIsNotQuoted(t *testing.T) {
	for _, v := range []any{"secret prompt", map[string]any{"malicious": "secret prompt"}} {
		if _, err := decodeVerdict(v); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v: got %v", v, err)
		}
	}
}
