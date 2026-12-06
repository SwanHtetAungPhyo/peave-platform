package router

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

//go:embed rules.json
var defaultRules []byte

type Tier int

const (
	Small Tier = iota + 1
	Medium
	Large
)

var tierName = map[Tier]string{
	Small:  "small",
	Medium: "medium",
	Large:  "large",
}

func (t Tier) String() string {
	return tierName[t]
}

func (t Tier) Up() Tier {
	return min(t+1, Large)
}

func (t *Tier) UnmarshalText(b []byte) error {
	for tier, name := range tierName {
		if name == string(b) {
			*t = tier
			return nil
		}
	}
	return fmt.Errorf("unknown tier %q", b)
}

type (
	Source string

	Input struct {
		Prompt  string   // last user message
		History []string // earlier user messages, oldest first
		System  string   // system prompt; read by the classifier, not the rules
		Costly  bool     // a wrong answer is expensive: go one tier up
	}
	Decision struct {
		Tier       Tier
		Source     Source
		RuleID     string  // set when Source is FromRule or FromHistory
		Raised     bool    // moved up because of Input.Costly or low confidence
		Confidence float64 // set when Source is FromAgent
		Version    string  // rules version that made the decision
	}
	config struct {
		Version      string       `json:"version"`
		DefaultTier  Tier         `json:"default_tier"`
		MaxScanBytes int          `json:"max_scan_bytes"`
		HistoryTurns int          `json:"history_turns"`
		Rules        []ruleConfig `json:"rules"`
	}
	ruleConfig struct {
		ID       string   `json:"id"`
		Tier     Tier     `json:"tier"`
		MaxBytes int      `json:"max_bytes"` // 0 means no limit
		Patterns []string `json:"patterns"`  // any one must match
		Unless   []string `json:"unless"`    // none may match
	}
	rule struct {
		id       string
		tier     Tier
		maxBytes int
		patterns []*regexp.Regexp
		unless   []*regexp.Regexp
	}
	Engine struct {
		cfg   config
		rules []rule
	}
)

const (
	FromRule    Source = "rule"
	FromHistory Source = "history"
	FromDefault Source = "default"
	FromAgent   Source = "agent"
)

var quoted = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”`)

func Default() (*Engine, error) { return New(bytes.NewReader(defaultRules)) }

func New(r io.Reader) (*Engine, error) {
	var cfg config
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("router: decode rules: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("router: unexpected data after rules")
	}
	if cfg.Version == "" || cfg.DefaultTier == 0 || cfg.MaxScanBytes <= 0 || cfg.HistoryTurns < 0 || len(cfg.Rules) == 0 {
		return nil, errors.New("router: version, default_tier, max_scan_bytes and rules are required; history_turns must not be negative")
	}

	e := &Engine{cfg: cfg}
	seen := map[string]bool{}
	for i, rc := range cfg.Rules {
		if rc.ID == "" || seen[rc.ID] {
			return nil, fmt.Errorf("router: rule %d: id %q is empty or repeated", i, rc.ID)
		}
		seen[rc.ID] = true
		if rc.Tier == 0 || rc.MaxBytes < 0 || len(rc.Patterns) == 0 {
			return nil, fmt.Errorf("router: rule %q: tier and patterns are required; max_bytes must not be negative", rc.ID)
		}
		patterns, err := compile(rc.Patterns)
		if err != nil {
			return nil, fmt.Errorf("router: rule %q: %w", rc.ID, err)
		}
		unless, err := compile(rc.Unless)
		if err != nil {
			return nil, fmt.Errorf("router: rule %q: %w", rc.ID, err)
		}
		e.rules = append(e.rules, rule{rc.ID, rc.Tier, rc.MaxBytes, patterns, unless})
	}
	return e, nil
}

// Decide uses the highest tier among matching rules; ties go to the earlier rule.
// When nothing matches, a follow-up such as "yes, do it" inherits a higher tier
// from the most recent earlier message that matched.
func (e *Engine) Decide(in Input) Decision {
	d := Decision{Tier: e.cfg.DefaultTier, Source: FromDefault, Version: e.cfg.Version}
	if r := e.match(in.Prompt); r != nil {
		d.Tier, d.Source, d.RuleID = r.tier, FromRule, r.id
	} else {
		oldest := max(0, len(in.History)-e.cfg.HistoryTurns)
		for i := len(in.History) - 1; i >= oldest; i-- {
			if r := e.match(in.History[i]); r != nil {
				if r.tier > d.Tier {
					d.Tier, d.Source, d.RuleID = r.tier, FromHistory, r.id
				}
				break
			}
		}
	}
	if in.Costly && d.Tier < Large {
		d.Tier, d.Raised = d.Tier.Up(), true
	}
	return d
}

func (e *Engine) match(prompt string) *rule {
	text := instruction(prompt, e.cfg.MaxScanBytes)
	if text == "" {
		return nil
	}
	var best *rule
	for i := range e.rules {
		r := &e.rules[i]
		if best != nil && r.tier <= best.tier {
			continue
		}
		if r.maxBytes > 0 && len(prompt) > r.maxBytes {
			continue
		}
		if matchAny(r.patterns, text) && !matchAny(r.unless, text) {
			best = r
		}
	}
	return best
}

func instruction(s string, limit int) string {
	var b strings.Builder
	for {
		before, rest, found := strings.Cut(s, "```")
		b.WriteString(before)
		if !found {
			break
		}
		b.WriteByte(' ')
		if _, s, found = strings.Cut(rest, "```"); !found {
			break
		}
	}
	text := b.String()
	if len(text) > limit {
		half := limit / 2
		text = text[:half] + "\n" + text[len(text)-half:]
	}
	return strings.TrimSpace(quoted.ReplaceAllString(text, " "))
}

func compile(patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile("(?i)(?:" + p + ")")
		if err != nil {
			return nil, err
		}
		if re.MatchString("") {
			return nil, fmt.Errorf("pattern %q matches empty text", p)
		}
		out = append(out, re)
	}
	return out, nil
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
