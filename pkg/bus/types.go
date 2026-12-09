package bus

import (
	"context"

	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type InboundMessage struct {
	// WorkspaceIdentity is set by the gateway adapter, never decoded from input.
	WorkspaceIdentity *workspaceaccess.Identity `json:"-"`
	Channel           string                    `json:"channel"`
	SenderID          string                    `json:"sender_id"`
	ChatID            string                    `json:"chat_id"`
	Content           string                    `json:"content"`
	Media             []string                  `json:"media,omitempty"`
	SessionKey        string                    `json:"session_key"`
	Metadata          map[string]string         `json:"metadata,omitempty"`
}

type OutboundAttachment struct {
	Path     string `json:"path"`
	Filename string `json:"filename,omitempty"`
}

type OutboundEmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

type OutboundEmbed struct {
	Title         string               `json:"title,omitempty"`
	Description   string               `json:"description,omitempty"`
	Color         int                  `json:"color,omitempty"`
	Footer        string               `json:"footer,omitempty"`
	TimestampUnix int64                `json:"timestamp_unix,omitempty"`
	Fields        []OutboundEmbedField `json:"fields,omitempty"`
}

type OutboundError struct {
	TechnicalDetails string `json:"technical_details,omitempty"`
	ReferenceID      string `json:"reference_id,omitempty"`
}

type OutboundMessage struct {
	// SendContext is the lifetime of the current transport call, not a persisted capability.
	SendContext       context.Context           `json:"-"`
	WorkspaceIdentity *workspaceaccess.Identity `json:"-"`
	Channel           string                    `json:"channel"`
	ChatID            string                    `json:"chat_id"`
	Subject           string                    `json:"subject,omitempty"`
	Content           string                    `json:"content"`
	Embeds            []OutboundEmbed           `json:"embeds,omitempty"`
	Attachments       []OutboundAttachment      `json:"attachments,omitempty"`
	Error             *OutboundError            `json:"error,omitempty"`
}
