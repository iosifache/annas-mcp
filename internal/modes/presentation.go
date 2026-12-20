package modes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/iosifache/annas-mcp/internal/anna"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Check the final protocol response, not just handlers: SDK errors can echo
// request arguments and upstream records can contain credential values.
type credentialTransport struct {
	mcp.Transport
	session *anna.MemberSession
}
type credentialConnection struct {
	mcp.Connection
	session *anna.MemberSession
}

func (t credentialTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return credentialConnection{c, t.session}, nil
}
func (c credentialConnection) Write(ctx context.Context, msg mcp.JSONRPCMessage) error {
	r, ok := msg.(*mcp.JSONRPCResponse)
	if !ok {
		return c.Connection.Write(ctx, msg)
	}
	if id := r.ID.Raw(); id != nil && c.session.ContainsCredential(fmt.Sprint(id)) {
		// Cannot echo the correlation ID safely. Report an uncorrelated error.
		return c.Connection.Write(ctx, &mcp.JSONRPCResponse{Error: errors.New("invalid request identifier")})
	}
	// Never forward raw error data, which may contain a provider response body.
	if r.Error != nil {
		msg = &mcp.JSONRPCResponse{ID: r.ID, Error: errors.New("library request failed")}
	} else {
		decoder := json.NewDecoder(bytes.NewReader(r.Result))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) != nil || c.sensitive(value) {
			msg = &mcp.JSONRPCResponse{ID: r.ID, Error: errors.New("library result unavailable")}
		}
	}
	return c.Connection.Write(ctx, msg)
}
func (c credentialConnection) sensitive(v any) bool {
	switch item := v.(type) {
	case json.Number:
		return c.session.ContainsCredential(item.String())
	case string:
		return c.session.ContainsCredential(item)
	case []any:
		for _, x := range item {
			if c.sensitive(x) {
				return true
			}
		}
	case map[string]any:
		for k, x := range item {
			if c.session.ContainsCredential(k) || c.sensitive(x) {
				return true
			}
		}
	}
	return false
}
