// Package mcp serves a single work over newline-delimited JSON-RPC.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Client is the complete authority needed by the stdio endpoint.
type Client interface {
	GetSnapshot(ctx context.Context, selectedWorkID string) (domain.EngineSnapshot, error)
	CaptureRevision(ctx context.Context, workID string) (domain.Revision, error)
	StartCheck(ctx context.Context, in domain.StartCheckInput) (domain.Check, error)
	GetRevisionDiff(ctx context.Context, req domain.DiffRequest) (domain.RevisionDiff, error)
}

type Server struct {
	workID string
	client Client
}

func NewServer(workID string, client Client) (*Server, error) {
	if strings.TrimSpace(workID) == "" || client == nil {
		return nil, errors.New("mcp: work ID and client are required")
	}
	return &Server{workID: workID, client: client}, nil
}

const maxLine = 2 << 20

// readLine drains oversized frames without ever decoding a suffix as a request.
func readLine(ctx context.Context, r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		for err == bufio.ErrBufferFull && ctx.Err() == nil {
			_, err = r.ReadSlice('\n')
		}
		if err == nil || err == io.EOF {
			return nil, nil // invalid frame
		}
		return nil, err
	}
	if err == io.EOF && len(line) > 0 {
		err = nil
	}
	line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
	if len(line) > maxLine {
		line = nil
	}
	return line, err
}

// Serve processes one request at a time. Cancellation can close a blocked
// pipe. A reader without Close must eventually unblock its own Read.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, maxLine+2)
	type frame struct {
		line []byte
		err  error
	}
	frames := make(chan frame, 1)
	for ctx.Err() == nil {
		// Only the reader can outlive cancellation. It never dispatches or writes.
		go func() {
			line, err := readLine(ctx, reader)
			frames <- frame{line, err}
		}()
		select {
		case <-ctx.Done():
			if c, ok := in.(io.Closer); ok {
				_ = c.Close()
			}
			return nil
		case f := <-frames:
			if f.err == io.EOF || ctx.Err() != nil {
				return nil
			}
			if f.err != nil {
				return f.err
			}
			reply := s.handle(ctx, f.line)
			if reply == nil || ctx.Err() != nil {
				continue
			}
			data, err := json.Marshal(reply)
			if err != nil {
				return err
			}
			if err := writeFrame(ctx, out, append(data, '\n')); err != nil && ctx.Err() == nil {
				return err
			}
		}
	}
	return nil
}

func writeFrame(ctx context.Context, out io.Writer, data []byte) error {
	if c, ok := out.(io.Closer); ok {
		closed := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			_ = c.Close()
			close(closed)
		})
		defer func() {
			if !stop() {
				<-closed
			}
		}()
	}
	n, err := out.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

type object = map[string]any

func rpcError(id jsontext.Value, code int, message string) object {
	return object{"jsonrpc": "2.0", "id": id, "error": object{"code": code, "message": message}}
}

func (s *Server) handle(ctx context.Context, line jsontext.Value) object {
	var req struct {
		Version string         `json:"jsonrpc"`
		ID      jsontext.Value `json:"id"`
		Method  string         `json:"method"`
		Params  jsontext.Value `json:"params"`
	}
	if !line.IsValid() {
		return rpcError(nil, -32700, "Parse error")
	}
	if json.Unmarshal(line, &req) != nil || req.Version != "2.0" || req.Method == "" {
		return rpcError(nil, -32600, "Invalid Request")
	}
	if req.ID == nil {
		return nil // Notifications cannot invoke tools.
	}
	if req.ID.Kind() != '"' && req.ID.Kind() != '0' {
		return rpcError(nil, -32600, "Invalid Request")
	}
	if req.Params == nil {
		req.Params = jsontext.Value("{}")
	}
	if req.Params.Kind() != '{' {
		return rpcError(req.ID, -32602, "Invalid params")
	}
	var result any
	switch req.Method {
	case "initialize":
		var params struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &params) != nil {
			return rpcError(req.ID, -32602, "Invalid params")
		}
		if params.Version != "2024-11-05" {
			params.Version = "2025-03-26"
		}
		result = object{
			"protocolVersion": params.Version,
			"capabilities":    object{"tools": object{}},
			"serverInfo":      object{"name": "agenthub-mcp", "version": "1"},
		}
	case "ping":
		result = object{}
	case "tools/list":
		result = object{"tools": tools}
	case "tools/call":
		return s.call(ctx, req.ID, req.Params)
	default:
		return rpcError(req.ID, -32601, "Method not found")
	}
	return success(req.ID, result)
}

func success(id jsontext.Value, result any) object {
	return object{"jsonrpc": "2.0", "id": id, "result": result}
}
