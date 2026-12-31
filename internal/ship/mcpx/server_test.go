package mcpx

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	sizeIn  struct{}
	sizeOut struct {
		Text string `json:"text"`
	}
)

type sizeTools struct{}

func (sizeTools) ToolProfile() string { return "size" }

func (sizeTools) RegisterTools(s *Server) {
	big := sizeOut{Text: strings.Repeat("x", MaxResultBytes)}

	AddTool(s, &mcp.Tool{Name: "big_read", Annotations: ReadOnly("Big read", false)}, func(context.Context, sizeIn) (sizeOut, error) {
		return big, nil
	})
	AddTool(s, &mcp.Tool{Name: "big_write", Annotations: Writes("Big write", false, false)}, func(context.Context, sizeIn) (sizeOut, error) {
		return big, nil
	})
	AddTool(s, &mcp.Tool{Name: "small_read", Annotations: ReadOnly("Small read", false)}, func(context.Context, sizeIn) (sizeOut, error) {
		return sizeOut{Text: "ok"}, nil
	})
	s.Narrow("big_read", "Pass a smaller range.")
}

func connect(t *testing.T, policy Policy) *mcp.ClientSession {
	t.Helper()

	return connectTo(t, t.Context(), watchsession.NewManager(nil), policy, sizeTools{})
}

func connectTo(t *testing.T, process context.Context, watch *watchsession.Manager, policy Policy, tools ToolRegistrar) *mcp.ClientSession { //nolint:revive // the context is the process of the server, not of this call
	t.Helper()

	collect := NewServer(policy, watch)
	collect.Mount(tools)
	srv := collect.Build(process, &mcp.Implementation{Name: "test", Version: "0"}, "")

	ct, st := mcp.NewInMemoryTransports()

	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})

	return cs
}

func TestSizeGuardRefusesLargeReadOnlyResults(t *testing.T) {
	t.Parallel()

	cs := connect(t, Policy{})

	for _, tc := range []struct {
		tool    string
		refused bool
	}{
		{tool: "big_read", refused: true},
		{tool: "big_write"},
		{tool: "small_read"},
	} {
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool})
		if err != nil {
			t.Fatal(err)
		}

		text, _ := res.Content[0].(*mcp.TextContent)
		if res.IsError != tc.refused {
			t.Fatalf("%s refused=%v want %v: %.100s", tc.tool, res.IsError, tc.refused, text.Text)
		}

		if tc.refused && !strings.Contains(text.Text, "Pass a smaller range.") {
			t.Fatalf("%s error lacks the hint: %s", tc.tool, text.Text)
		}
	}
}

func TestPolicyFiltersTools(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		policy Policy
		want   int
	}{
		{policy: Policy{}, want: 3},
		{policy: Policy{ReadOnly: true}, want: 2},
		{policy: Policy{Profiles: []string{"size"}}, want: 3},
		{policy: Policy{Profiles: []string{"other"}}, want: 0},
	} {
		res, err := connect(t, tc.policy).ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}

		if len(res.Tools) != tc.want {
			t.Fatalf("policy %q: %d tools, want %d", tc.policy, len(res.Tools), tc.want)
		}
	}
}

func TestDecodeFile(t *testing.T) {
	t.Parallel()

	if data, err := DecodeFile(base64.StdEncoding.EncodeToString([]byte("abc"))); err != nil || string(data) != "abc" {
		t.Fatalf("decode=%q error=%v", data, err)
	}

	for _, bad := range []string{"", "%%%", strings.Repeat("A", (MaxFileBytes/3+2)*4)} {
		if _, err := DecodeFile(bad); err == nil {
			t.Fatalf("accepted %.20q", bad)
		}
	}
}
