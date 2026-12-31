package mcpx

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MaxFileBytes bounds a file passed to a tool as base64 content.
const MaxFileBytes = 32 << 20

// DecodeFile decodes a file passed to a tool as standard base64 and refuses
// an empty file or one over MaxFileBytes.
func DecodeFile(data string) ([]byte, error) {
	switch {
	case data == "":
		return nil, errors.New("the file is empty; pass its bytes as base64 in data")
	case base64.StdEncoding.DecodedLen(len(data)) > MaxFileBytes+2:
		return nil, fmt.Errorf("the file is over %d MB; tools take files up to %d MB, use the web UI for larger ones", MaxFileBytes>>20, MaxFileBytes>>20)
	}

	out, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("data is not standard base64: %w", err)
	}

	if len(out) > MaxFileBytes {
		return nil, fmt.Errorf("the file is over %d MB; tools take files up to %d MB, use the web UI for larger ones", MaxFileBytes>>20, MaxFileBytes>>20)
	}

	return out, nil
}

// MaxResultBytes bounds the text a read-only tool may return: about 20,000
// tokens at four characters a token.
const MaxResultBytes = 80_000

// NothingDeleted is the note of a tool that deletes only with confirm=true.
const NothingDeleted = "Nothing was deleted. Ask the user, then call again with confirm=true."

// Policy selects the tools a server offers. Empty Profiles means every
// feature; ReadOnly drops the tools that change the watch or the account.
type Policy struct {
	Profiles []string
	ReadOnly bool
}

// ParsePolicy reads a comma-separated profile list and checks each name
// against the known profiles.
func ParsePolicy(profiles string, readOnly bool, known []string) (Policy, error) {
	p := Policy{ReadOnly: readOnly}

	for name := range strings.SplitSeq(profiles, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}

		if !slices.Contains(known, name) {
			return Policy{}, fmt.Errorf("unknown tool profile %q; use %s", name, strings.Join(known, ", "))
		}

		if !slices.Contains(p.Profiles, name) {
			p.Profiles = append(p.Profiles, name)
		}
	}

	slices.Sort(p.Profiles)

	return p, nil
}

// String describes a restricting policy for a server's source name, e.g.
// "tools=settings,workouts read-only"; it is "" for the default policy.
func (p Policy) String() string {
	var parts []string
	if len(p.Profiles) > 0 {
		parts = append(parts, "tools="+strings.Join(p.Profiles, ","))
	}

	if p.ReadOnly {
		parts = append(parts, "read-only")
	}

	return strings.Join(parts, " ")
}

func (p Policy) allows(profile string, readOnly bool) bool {
	if p.ReadOnly && !readOnly {
		return false
	}

	return len(p.Profiles) == 0 || slices.Contains(p.Profiles, profile)
}

// Server collects the tools, prompts and resources of the features under a
// policy, then builds the protocol server. Collecting first lets the server
// instructions name only the tools that are on.
type Server struct {
	policy    Policy
	watch     *watchsession.Manager
	profile   string
	readOnly  map[string]bool
	hints     map[string]string
	tools     []func(*mcp.Server)
	prompts   []prompt
	resources []func(*mcp.Server)
}

type prompt struct {
	prompt  *mcp.Prompt
	handler mcp.PromptHandler
	needs   []string
}

// NewServer starts a collection under the policy. watch is lent to the tools that ask
// for it, and its gate admits every call.
func NewServer(policy Policy, watch *watchsession.Manager) *Server {
	return &Server{policy: policy, watch: watch, readOnly: map[string]bool{}, hints: map[string]string{}}
}

// Mount registers one feature's tools, prompts and resources.
func (s *Server) Mount(r ToolRegistrar) {
	s.profile = r.ToolProfile()
	r.RegisterTools(s)

	if p, ok := r.(PromptRegistrar); ok {
		p.RegisterPrompts(s)
	}

	if res, ok := r.(ResourceRegistrar); ok && s.policy.allows(s.profile, true) {
		res.RegisterResources(s)
	}

	s.profile = ""
}

// AddTool adds the tool when the policy allows it. A tool is read-only when
// its annotations say so. An error of run drops its answer.
func AddTool[In, Out any](s *Server, t *mcp.Tool, run func(context.Context, In) (Out, error)) {
	readOnly := t.Annotations != nil && t.Annotations.ReadOnlyHint
	if !s.policy.allows(s.profile, readOnly) {
		return
	}

	s.readOnly[t.Name] = readOnly
	s.tools = append(s.tools, func(srv *mcp.Server) {
		mcp.AddTool(srv, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := run(ctx, in)

			return nil, out, err
		})
	})
}

// AddWatchTool is AddTool for a tool that is lent the watch.
func AddWatchTool[In, Out any](s *Server, t *mcp.Tool, run func(context.Context, *watchsession.Session, In) (Out, error)) {
	AddTool(s, t, func(ctx context.Context, in In) (Out, error) {
		return s.watch.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (Out, error) { return run(ctx, sess, in) })
	})
}

// Narrow tells the caller of a read-only tool how to ask for less when its
// result is too large.
func (s *Server) Narrow(tool, hint string) { s.hints[tool] = hint }

// AddPrompt adds the prompt when every tool it names is on. text writes what the user
// would say, from the arguments of the prompt.
func (s *Server) AddPrompt(p *mcp.Prompt, text func(arguments map[string]string) string, tools ...string) {
	answer := func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{
			Description: p.Title,
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text(req.Params.Arguments)}}},
		}, nil
	}

	s.prompts = append(s.prompts, prompt{prompt: p, handler: answer, needs: tools})
}

// AddResource adds a resource of the feature being mounted: what read returns, as
// JSON text.
func (s *Server) AddResource(r *mcp.Resource, read func(context.Context) (any, error)) {
	s.resources = append(s.resources, func(srv *mcp.Server) {
		srv.AddResource(r, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			value, err := read(ctx)
			if err != nil {
				return nil, err
			}

			data, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				return nil, err
			}

			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: r.URI, MIMEType: r.MIMEType, Text: string(data)}}}, nil
		})
	})
}

// Has reports whether a tool is on.
func (s *Server) Has(tools ...string) bool {
	for _, name := range tools {
		if _, ok := s.readOnly[name]; !ok {
			return false
		}
	}

	return true
}

// schemas keeps the JSON schemas made from the Go types of the tools. Making
// them takes most of the start of a server, and the contract tests start hundreds.
var schemas = mcp.NewSchemaCache()

// Build creates the protocol server with the collected features. Their calls belong
// to the process, whose context it gets.
func (s *Server) Build(process context.Context, impl *mcp.Implementation, instructions string) *mcp.Server {
	srv := mcp.NewServer(impl, &mcp.ServerOptions{Instructions: instructions, SchemaCache: schemas})

	for _, add := range s.tools {
		add(srv)
	}

	for _, p := range s.prompts {
		if s.Has(p.needs...) {
			srv.AddPrompt(p.prompt, p.handler)
		}
	}

	for _, add := range s.resources {
		add(srv)
	}

	srv.AddReceivingMiddleware(admit(process, s.watch.Gate()), s.sizeGuard)

	return srv
}

// The requests that run code of a feature.
const (
	callTool     = "tools/call"
	readResource = "resources/read"
)

// admit makes a call a job of the process: a stopping process refuses it, and one
// that runs ends with the process, which waits for it. It is no operation, because
// the server does not look whether the watch is still there during one.
func admit(process context.Context, gate *lifecycle.Gate) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != callTool && method != readResource {
				return next(ctx, method, req)
			}

			release, err := gate.EnterJob(ctx)
			if err != nil {
				return refused(method, err)
			}
			defer release()

			ctx, cancel := context.WithCancel(ctx)
			defer cancel()

			stop := context.AfterFunc(process, cancel)
			defer stop()

			return next(ctx, method, req)
		}
	}
}

// refused answers a call that did not start. The model reads the result of a tool,
// not an error of the protocol.
func refused(method string, err error) (mcp.Result, error) {
	if method != callTool {
		return nil, err
	}

	result := &mcp.CallToolResult{}
	result.SetError(err)

	return result, nil
}

// sizeGuard replaces a too-large result of a read-only tool with an error
// that says how to narrow the request. Results of tools that change
// something pass unchanged, so a completed write is never reported as failed.
func (s *Server) sizeGuard(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if err != nil || method != callTool {
			return res, err
		}

		params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
		if !ok || !s.readOnly[params.Name] {
			return res, nil
		}

		result, ok := res.(*mcp.CallToolResult)
		if !ok || result.IsError {
			return res, nil
		}

		size := resultSize(result)
		if size <= MaxResultBytes {
			return res, nil
		}

		hint := s.hints[params.Name]
		if hint == "" {
			hint = "Ask for less."
		}

		text := fmt.Sprintf("The result of %s is %d KB, more than the %d KB limit for one answer. %s", params.Name, size/1000, MaxResultBytes/1000, hint)

		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
	}
}

// resultSize is the length of the text the client reads: the text content,
// or the structured content when there is no text.
func resultSize(r *mcp.CallToolResult) int {
	n := 0

	for _, c := range r.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			n += len(t.Text)
		}
	}

	if n == 0 && r.StructuredContent != nil {
		if data, err := json.Marshal(r.StructuredContent); err == nil {
			n = len(data)
		}
	}

	return n
}
