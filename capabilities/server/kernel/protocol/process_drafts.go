package protocol

import (
	"encoding/json"
	"fmt"
	"strings"

	"platformserver/platform"
)

const (
	ProcessType         = "build.process"
	SchemaProcess       = ProcessType + ".publish"
	SchemaProcessRun    = ProcessType + ".run"
	SchemaProcessPause  = ProcessType + ".pause"
	SchemaProcessResume = ProcessType + ".resume"
)

type Process struct {
	platform.Record
	Name        string                  `json:"name" field:"required,search"`
	Title       string                  `json:"title" field:"required,search"`
	Kind        string                  `json:"kind,omitempty" enum:"flow,automation" title:"Authoring shape"`
	Object      string                  `json:"object,omitempty" title:"Source object"`
	Trigger     *platform.Expr          `json:"trigger,omitempty" type:"json"`
	Repeat      bool                    `json:"repeat,omitempty"`
	When        string                  `json:"when,omitempty" title:"Start state" help:"Record start state"`
	Manual      bool                    `json:"manual,omitempty" title:"Manual start"`
	Every       string                  `json:"every,omitempty" title:"Repeat every" help:"A period such as 15m, 1h or 24h; empty: not scheduled"`
	Scheduler   string                  `json:"scheduler,omitempty" field:"readonly" title:"Runs as"`
	Input       json.RawMessage         `json:"input,omitempty" type:"json" title:"Default input"`
	InputSchema *platform.ValueSchema   `json:"inputSchema,omitempty" type:"json" title:"Input schema"`
	Continuous  *platform.Continuous    `json:"continuous,omitempty" type:"json" title:"Continuous intake" help:"Continuous source intake"`
	Steps       []ProcessStep           `json:"steps" field:"aside"`
	Lanes       []ProcessLane           `json:"lanes,omitempty" field:"aside" title:"Lanes"`
	Layout      map[string]NodePosition `json:"layout,omitempty" type:"json" title:"Canvas layout"`
	PauseReason string                  `json:"pauseReason,omitempty" field:"readonly"`
	Paused      bool                    `json:"paused,omitempty" field:"readonly"`
	State       string                  `json:"state" field:"readonly" choices:"draft,published"`
	Version     int                     `json:"version,omitempty" field:"readonly"`
	Published   string                  `json:"published,omitempty" field:"readonly,internal" type:"longtext"`
	Versions    []string                `json:"versions,omitempty" field:"readonly"`
}

type ProcessLane struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

type NodePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type OperationRef struct {
	App     string `json:"app,omitempty"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

type ProcessStep struct {
	Name           string                      `json:"name"`
	Title          string                      `json:"title,omitempty"`
	Notify         *NotificationEffect         `json:"notify,omitempty" type:"json"`
	Message        *MessageEffect              `json:"message,omitempty" type:"json"`
	Kind           string                      `json:"kind" enum:"payload,query,notify,post_message,action,transform,branch,switch,foreach,while,fork,join,ask,wait,subflow,ai,compute,end,fail,break,continue"`
	Lane           string                      `json:"lane,omitempty" title:"Lane" help:"The lane responsible for this step"`
	Inputs         map[string]platform.Binding `json:"inputs,omitempty" type:"json"`
	Balance        map[string]BalanceRule      `json:"balance,omitempty" type:"json" title:"Balance" help:"Action inputs filled with the member of a role who has the fewest open records of this object in that field"`
	Value          *platform.Binding           `json:"value,omitempty" type:"json"`
	Target         *platform.Binding           `json:"target,omitempty" type:"json"`
	Condition      *platform.Expr              `json:"condition,omitempty" type:"json"`
	Collection     *platform.Binding           `json:"collection,omitempty" type:"json"`
	WaitUntil      *platform.Binding           `json:"waitUntil,omitempty" type:"json" title:"Wait until" help:"Wait until timestamp"`
	Cases          map[string]string           `json:"cases,omitempty" type:"json"`
	Branches       []string                    `json:"branches,omitempty"`
	Next           string                      `json:"next,omitempty"`
	Error          string                      `json:"error,omitempty"`
	Ask            string                      `json:"ask,omitempty"`
	Answers        []string                    `json:"answers,omitempty"`
	Act            string                      `json:"act,omitempty"`
	Protocol       string                      `json:"protocol,omitempty"`
	App            string                      `json:"app,omitempty"`
	Query          string                      `json:"query,omitempty"`
	QueryVersion   int                         `json:"queryVersion,omitempty" title:"Query version" help:"Retained query version"`
	Function       *platform.FunctionRef       `json:"function,omitempty" type:"json"`
	Operation      *OperationRef               `json:"operation,omitempty" type:"json"`
	Body           string                      `json:"body,omitempty"`
	MaxIterations  int                         `json:"maxIterations,omitempty"`
	Concurrency    int                         `json:"concurrency,omitempty"`
	Mode           string                      `json:"mode,omitempty" enum:"all,any"`
	TimeoutSeconds int                         `json:"timeoutSeconds,omitempty"`
	UntilSeconds   int                         `json:"untilSeconds,omitempty"`
	RetryAttempts  int                         `json:"retryAttempts,omitempty"`
	RetryBackoffMs int                         `json:"retryBackoffMs,omitempty"`
	Flow           string                      `json:"flow,omitempty"`
	FlowVersion    int                         `json:"flowVersion,omitempty"`
}

type FunctionOutcome struct {
	State   string
	Output  string
	Reason  string
	Sources []string
}

type BalanceRule struct {
	App  string              `json:"app"`
	Role string              `json:"role"`
	Open map[string][]string `json:"open,omitempty"`
}

type NotificationEffect struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Role  string `json:"role,omitempty"`
	Field string `json:"field,omitempty"`
}

func (n NotificationEffect) Check() error {
	if strings.TrimSpace(n.Title) == "" || strings.TrimSpace(n.Body) == "" || (n.Role == "") == (n.Field == "") {
		return fmt.Errorf("A notification needs a title, message and one recipient: a role or a member field of its record")
	}
	return nil
}

type MessageEffect struct {
	Channel       string   `json:"channel"`
	Body          string   `json:"body,omitempty"`
	IncludeRecord bool     `json:"includeRecord,omitempty"`
	Refs          []string `json:"refs,omitempty"`
	Mentions      []string `json:"mentions,omitempty"`
}

func (m MessageEffect) Check() error {
	if strings.TrimSpace(m.Channel) == "" || (strings.TrimSpace(m.Body) == "" && !m.IncludeRecord && len(m.Refs) == 0) {
		return fmt.Errorf("A channel message needs a target channel and either message text or a record reference")
	}
	return nil
}
