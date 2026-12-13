package chat

// Conversation contract: bounded, strictly ordered messages from the browser.

import (
	"fmt"
	"strings"
)

const (
	// MaxMessages bounds one conversation request.
	MaxMessages = 20
	// MaxMessageBytes bounds one message.
	MaxMessageBytes = 32 << 10
	// MaxConversationBytes bounds the whole conversation.
	MaxConversationBytes = 128 << 10
)

// Message is one conversation turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Validate enforces alternating user/assistant turns, starting and ending
// with user, plus size limits. The browser is never trusted to enforce this.
func Validate(msgs []Message) error {
	if len(msgs) == 0 {
		return fmt.Errorf("messages are required")
	}
	if len(msgs) > MaxMessages {
		return fmt.Errorf("at most %d messages are allowed", MaxMessages)
	}
	total := 0
	for i, m := range msgs {
		want := "user"
		if i%2 == 1 {
			want = "assistant"
		}
		if m.Role != want {
			return fmt.Errorf("message %d role %q, want %q (alternating from user)", i, m.Role, want)
		}
		if strings.TrimSpace(m.Content) == "" {
			return fmt.Errorf("message %d is empty", i)
		}
		if len(m.Content) > MaxMessageBytes {
			return fmt.Errorf("message %d exceeds %d bytes", i, MaxMessageBytes)
		}
		total += len(m.Content)
	}
	if msgs[len(msgs)-1].Role != "user" {
		return fmt.Errorf("conversation must end with a user message")
	}
	if total > MaxConversationBytes {
		return fmt.Errorf("conversation exceeds %d bytes", MaxConversationBytes)
	}
	return nil
}
