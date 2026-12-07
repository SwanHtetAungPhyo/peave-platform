package connector

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"strings"
	"time"
)

type (
	Connector interface {
		Stream(ctx context.Context, req Request) iter.Seq2[Event, error]
	}
	Request struct {
		Model        string
		Message      []Message
		MaxToken     int
		Temperature  *float64
		Effort       Effort // empty for the model's default
		Tools        []Tool
		OutPutSchema json.RawMessage
	}
	Role    string
	Effort  string
	Message struct {
		Role       Role
		Text       string
		ToolCalls  []ToolCall
		ToolCallId string
	}
	Tool struct {
		Name, Description string
		Parameters        json.RawMessage
	}
	ToolCall struct {
		ID, Name, Args string
	}
	Event struct {
		Text     string
		ToolCall *ToolCall
		Finish   Finish
		Usage    *Usage
		Model    string // the model that answered; set by Resilient
	}
	Finish string
	Kind   string
	Usage  struct {
		PromptTokens, CompleteToken int64
	}
	Error struct {
		Kind       Kind
		RetryAfter time.Duration
		Err        error
	}
	Result struct {
		Text      string
		ToolCalls []ToolCall
		Finish    Finish
		Usage     *Usage
		Model     string
	}
)

func (e *Error) Error() string { return "connector: " + string(e.Kind) }
func (e *Error) Unwrap() error { return e.Err }

var ErrIncomplete = errors.New("connector: stream ended without a finish event")

const (
	EffortLow      Effort = "low"
	EffortMedium   Effort = "medium"
	EffortHigh     Effort = "high"
	EffortMax      Effort = "max"
	System         Role   = "system"
	User           Role   = "user"
	Assistant      Role   = "assistant"
	ToolRole       Role   = "tool"
	Stop           Finish = "stop"
	Length         Finish = "length"
	Filtered       Finish = "content_filter"
	ToolCalls      Finish = "tool_calls"
	RateLimited    Kind   = "rate_limited"
	Unavailable    Kind   = "unavailable" // overloaded, 5xx or network failure
	InvalidRequest Kind   = "invalid_request"
	ContextTooLong Kind   = "context_too_long"
	UnknownModel   Kind   = "unknown_model"
	NoEffort       Kind   = "no_effort"    // the model has no effort levels
	Unauthorized   Kind   = "unauthorized" // the gateway's provider key is bad
)

func Collect(stream iter.Seq2[Event, error]) (Result, error) {
	var text strings.Builder
	var r Result
	for ev, err := range stream {
		if err != nil {
			return Result{}, err
		}
		text.WriteString(ev.Text)
		if ev.ToolCall != nil {
			r.ToolCalls = append(
				r.ToolCalls,
				*ev.ToolCall,
			)
		}
		if ev.Finish != "" {
			r.Finish, r.Usage, r.Model, r.Text = ev.Finish, ev.Usage, ev.Model, text.String()
			return r, nil
		}
	}
	return Result{}, ErrIncomplete
}
