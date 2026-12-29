// Package access defines the restricted agent protocol. Only the owner sees
// Rule and Profile. Session clients receive an Operation, never its binding.
package access

import (
	"context"
	"encoding/json"
	"time"
)

const SocketEnv = "KF_AGENT_SOCKET"

type Profile struct {
	Name       string `json:"name"`
	TTLSeconds int    `json:"ttlSeconds"`
	MaxCalls   int    `json:"maxCalls"`
	Budget     int    `json:"budget,omitempty"`
	Rules      []Rule `json:"rules"`
}
type Operation struct {
	Name      string         `json:"name"`
	Service   string         `json:"service"`
	Kind      string         `json:"kind"` // api, mcp, command, deliver
	Method    string         `json:"method,omitempty"`
	Path      string         `json:"path,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"` // fixed public MCP arguments
	Approval  bool           `json:"approval,omitempty"`
	Cost      int            `json:"cost,omitempty"`
}
type Rule struct {
	Operation
	Catalog  string     `json:"catalog,omitempty"`  // mcp, opentrack, encephalon or openapi
	Member   string     `json:"member,omitempty"`   // exact Code Mode operation
	SpecPath string     `json:"specPath,omitempty"` // same-origin OpenAPI document
	Public   bool       `json:"public,omitempty"`   // explicitly unauthenticated service
	Origin   string     `json:"origin,omitempty"`
	Ref      string     `json:"ref,omitempty"`
	Header   string     `json:"header,omitempty"`
	Prefix   string     `json:"prefix,omitempty"`
	Fields   []string   `json:"fields,omitempty"`
	Command  []string   `json:"command,omitempty"`
	Env      string     `json:"env,omitempty"`
	Target   string     `json:"target,omitempty"`
	LocalEnv string     `json:"localEnv,omitempty"` // private owner path, mutually exclusive with target
	Key      string     `json:"key,omitempty"`
	Item     string     `json:"item,omitempty"`
	GitHub   *GitHubApp `json:"github,omitempty"`
}
type GitHubApp struct {
	AppID          int64  `json:"appId"`
	InstallationID int64  `json:"installationId"`
	Repository     string `json:"repository"`
}

// Request is sent over the mounted session socket. Action is session,
// permissions, services, invoke, request, call, deliver or requestAccess.
type Request struct {
	Action    string         `json:"action"`
	Name      string         `json:"name,omitempty"`
	Service   string         `json:"service,omitempty"`
	Method    string         `json:"method,omitempty"`
	Path      string         `json:"path,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}
type Session struct {
	ID         string      `json:"id"`
	Profile    string      `json:"profile"`
	Expires    time.Time   `json:"expires"`
	Remaining  int         `json:"remaining"`
	Budget     int         `json:"budget"`
	Revoked    bool        `json:"revoked"`
	Operations []Operation `json:"operations"`
}
type Pending struct {
	ID          string    `json:"id"`
	Operation   Operation `json:"operation"`
	Destination string    `json:"destination,omitempty"`
}
type Event struct {
	Time   time.Time `json:"time"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}
type Report struct {
	Session Session   `json:"session"`
	Pending []Pending `json:"pending"`
	Events  []Event   `json:"events"`
}
type Dispatch func(context.Context, Rule) (any, error)
type Send func(context.Context, Request) (json.RawMessage, error)
