package mcp

import (
	"context"
	"errors"
	"strings"

	"github.com/dop251/goja"

	"keyfold/internal/access"
)

func agentOps(send access.Send) ops {
	return ops{send: send, requirement: "Requires an active Keyfold agent session."}
}

var agentAPI = []apiFunction{
	{"kf.session", "kf.session()", "Inspect this session and its remaining limits."},
	{"kf.permissions", "kf.permissions()", "List allowed operations and their required inputs."},
	{"kf.services", "kf.services()", "List available services."},
	{"kf.request", "kf.request({service: string, method: string, path: string})", "Make an allowed API request."},
	{"kf.call", "kf.call({service: string, tool: string, arguments: object})", "Call an allowed MCP tool with its declared arguments."},
	{"kf.invoke", "kf.invoke({name: string})", "Run a declared operation by name."},
	{"kf.deliver", "kf.deliver({name: string})", "Use a delivery from kf.permissions(), for example env.STRIPE_SECRET_KEY after kf init. Returns only a status or a pending approval."},
	{"kf.requestAccess", "kf.requestAccess({name: string})", "Request approval for a declared operation."},
}

func bindAgent(vm *goja.Runtime, ctx context.Context, kf *goja.Object, send access.Send) {
	for _, fn := range agentAPI {
		action := strings.TrimPrefix(fn.Name, "kf.")
		arity := 1
		switch action {
		case "session", "services", "permissions":
			arity = 0
		}
		run := bind(vm, ctx, func(in map[string]any) (any, error) {
			req := access.Request{Action: action}
			// Require the exact fields of this method. The script cannot select
			// another action or pass owner-only fields alongside a valid request.
			switch action {
			case "request":
				req.Service, _ = in["service"].(string)
				req.Method, _ = in["method"].(string)
				req.Path, _ = in["path"].(string)
				if len(in) != 3 || req.Service == "" || req.Method == "" || req.Path == "" {
					return nil, errors.New("invalid request")
				}
			case "call":
				req.Service, _ = in["service"].(string)
				req.Tool, _ = in["tool"].(string)
				req.Arguments, _ = in["arguments"].(map[string]any)
				if len(in) != 3 || req.Service == "" || req.Tool == "" || req.Arguments == nil {
					return nil, errors.New("invalid call")
				}
			case "invoke", "deliver", "requestAccess":
				req.Name, _ = in["name"].(string)
				if len(in) != 1 || req.Name == "" {
					return nil, errors.New("expected an operation name")
				}
			}
			result, err := send(ctx, req)
			if err != nil {
				return nil, errors.New("session operation failed")
			}
			return result, nil
		})
		kf.Set(action, func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) != arity {
				panic(vm.NewGoError(errors.New("invalid argument count")))
			}
			return run(call)
		})
	}
}
