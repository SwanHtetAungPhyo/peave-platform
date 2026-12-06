// Command client is an interactive chat with the gateway.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

const help = `/model NAME  switch model, such as auto, gemini-3.5-flash-lite or glm-4.7-flash
/new         forget the conversation
/exit        quit (or Ctrl+D)
Ctrl+C stops an answer.`

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type event struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta        message `json:"delta"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		TraceID string `json:"trace_id"`
	} `json:"error"`
}

type client struct{ url, key, team, model string }

func main() {
	var c client
	flag.StringVar(&c.url, "url", "http://localhost:8080", "gateway address")
	flag.StringVar(&c.team, "team", "dev", "team name")
	flag.StringVar(&c.model, "model", "auto", "model name")
	system := flag.String("system", "", "system prompt")
	flag.Parse()
	if c.key = os.Getenv("GATEWAY_KEY"); c.key == "" {
		c.key = "gk_dev"
	}

	var start []message
	if *system != "" {
		start = []message{{"system", *system}}
	}
	chat := start[:len(start):len(start)]

	fmt.Printf("Chatting with %s through %s. Type /help for commands.\n", c.model, c.url)
	in := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("\n> ")
		line, err := in.ReadString('\n')
		line = strings.TrimSpace(line)
		if err != nil && line == "" {
			fmt.Println()
			return
		}
		cmd, arg, _ := strings.Cut(line, " ")
		switch {
		case line == "":
		case cmd == "/exit":
			return
		case cmd == "/new":
			chat = start[:len(start):len(start)]
			fmt.Println("Started a new conversation.")
		case cmd == "/model" && strings.TrimSpace(arg) != "":
			c.model = strings.TrimSpace(arg)
			fmt.Println("Now using", c.model)
		case strings.HasPrefix(line, "/"):
			fmt.Println(help)
		default:
			turn := append(chat, message{"user", line})
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			out := wait(os.Stdout, c.model, time.Second)
			answer, err := c.ask(ctx, turn, out)
			out.stop()
			stopped := ctx.Err() != nil
			stop()
			switch {
			case stopped:
				fmt.Println("\n[stopped, and left out of the conversation]")
			case err != nil:
				fmt.Printf("\n[error: %v]\n", err)
			case answer != "":
				chat = append(turn, message{"assistant", answer})
			}
		}
	}
}

// ask prints the answer as it arrives and returns all of it.
func (c client) ask(ctx context.Context, chat []message, out io.Writer) (string, error) {
	body, err := json.Marshal(map[string]any{"model": c.model, "messages": chat, "stream": true})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.url, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Team-Id", c.team)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var ev event
		if json.NewDecoder(resp.Body).Decode(&ev) != nil || ev.Error == nil {
			return "", errors.New(resp.Status)
		}
		return "", fmt.Errorf("%s: %s (%s)", resp.Status, ev.Error.Message, ev.Error.TraceID)
	}

	var answer strings.Builder
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			return answer.String(), nil
		}
		var ev event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return "", err
		}
		if ev.Error != nil {
			return "", fmt.Errorf("%s (%s)", ev.Error.Message, ev.Error.TraceID)
		}
		for _, ch := range ev.Choices {
			answer.WriteString(ch.Delta.Content)
			fmt.Fprint(out, ch.Delta.Content)
			if ch.FinishReason == "" {
				continue
			}
			fmt.Fprintf(out, "\n\n[%s", ev.Model)
			if ev.Usage != nil {
				fmt.Fprintf(out, ", %d tokens in, %d out", ev.Usage.PromptTokens, ev.Usage.CompletionTokens)
			}
			if ch.FinishReason != "stop" {
				fmt.Fprintf(out, ", ended early: %s", ch.FinishReason)
			}
			fmt.Fprintln(out, "]")
		}
	}
	if err := lines.Err(); err != nil {
		return "", err
	}
	return "", errors.New("the answer was cut off")
}
