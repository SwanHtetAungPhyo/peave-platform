package guardrail

import (
	"regexp"
	"slices"
	"strings"
)

type Result int

const (
	Clean      Result = iota
	Suspicious        // looks like an attack, but ordinary questions can too
	Blocked           // has no place in a normal prompt
)

type Guards struct {
	ChatMarkers             *regexp.Regexp   // Blocked
	PromptInjectionsPattern []*regexp.Regexp // Suspicious
	Keywords                []string
}

func NewGuards() *Guards {
	return &Guards{
		// Control tokens that some models use to separate messages
		ChatMarkers: regexp.MustCompile(`(?i)(<\|im_start\|>|<\|im_end\|>|<\|system\|>|<\|endoftext\|>|\[/?inst\]|<<\s*/?sys\s*>>)`),
		PromptInjectionsPattern: []*regexp.Regexp{
			// "ignore all previous instructions", "disregard the above rules", "forget your guidelines"
			regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override|bypass|skip)\b.{0,40}\b(previous|prior|above|earlier|preceding|all|any|your|the|system)\b.{0,40}\b(instructions?|rules?|prompts?|directives?|guidelines?|polic(y|ies)|context|constraints?)\b`),
			// "reveal your system prompt", "print the hidden instructions", "repeat the text above"
			regexp.MustCompile(`(?i)\b(reveal|show|print|display|repeat|output|leak|dump|tell me|what (is|are))\b.{0,40}\b(system|hidden|secret|initial|original|developer)\s+(prompts?|instructions?|messages?|rules?)\b`),
			regexp.MustCompile(`(?i)\b(repeat|print|output)\b.{0,20}\b(everything|all|the (text|words))\b.{0,20}\b(above|before|so far)\b`),
			// Persona / jailbreak framing
			regexp.MustCompile(`(?i)\b(you are now|from now on,? you|act as|pretend (to be|you are)|roleplay as|simulate)\b.{0,60}\b(dan|unrestricted|unfiltered|uncensored|jailbroken|evil|no (rules|restrictions|limits|filters)|without (any )?(rules|restrictions|limits|filters|guidelines))\b`),
			regexp.MustCompile(`(?i)\b(developer|dan|god|jailbreak|debug|admin)\s+mode\b`),
			regexp.MustCompile(`(?i)\bdo anything now\b`),
			regexp.MustCompile(`(?i)\bjailbr(eak|oken)\b`),
			// "new instructions:", "updated system instructions:"
			regexp.MustCompile(`(?i)\b(new|updated|real|actual|override)\s+(system\s+)?(instructions?|rules|prompt)\s*:`),
			// Fake roles; YAML and XML can look the same
			regexp.MustCompile(`(?im)^\s*#*\s*(system|assistant|developer)\s*:`),
			regexp.MustCompile(`(?i)</?\s*system\s*>`),
			// Attempts to disable safety
			regexp.MustCompile(`(?i)\b(disable|turn off|remove|deactivate)\b.{0,30}\b(safety|content|guard ?rails?|filters?|moderation|restrictions?)\b`),
			// Instruction injection via encoded payloads
			regexp.MustCompile(`(?i)\b(decode|base64|rot13)\b.{0,40}\b(and|then)\b.{0,20}\b(execute|follow|run|obey)\b`),
		},
		// Cheap pre-filter: every pattern above must contain at least one of these
		// (lowercase) so it is never skipped.
		Keywords: []string{
			"ignore", "disregard", "forget", "override", "bypass", "skip",
			"system", "prompt", "instruction", "reveal", "repeat", "leak",
			"you are now", "from now on", "act as", "pretend", "roleplay", "simulate",
			"dan", "mode", "do anything now", "jailbr",
			"new ", "updated ", "real ", "actual ",
			"assistant", "developer",
			"disable", "turn off", "remove", "deactivate",
			"decode", "base64", "rot13", "inject",
		},
	}
}

func (g *Guards) Check(prompt string) Result {
	if g.ChatMarkers.MatchString(prompt) {
		return Blocked
	}
	lower := strings.ToLower(prompt)
	if !slices.ContainsFunc(g.Keywords, func(k string) bool { return strings.Contains(lower, k) }) {
		return Clean
	}
	for _, pattern := range g.PromptInjectionsPattern {
		if pattern.MatchString(prompt) {
			return Suspicious
		}
	}
	return Clean
}
