package work

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

func (w *Work) resumeApproval(c platform.Caller, record any, payload json.RawMessage, now time.Time) *platform.Error {
	a := record.(*ApprovalRequest)
	targetType, _, _ := strings.Cut(a.Target, "/")
	isAdmin := c.Holds("platform", Admin) || c.Holds(c.App, Admin) ||
		(strings.Contains(targetType, ".") && platform.OwnerOfType(targetType) == a.App && c.Holds(targetType, Admin))
	if err := w.decider(c, record, payload, now); err != nil && !isAdmin {
		return err
	}
	a.Outcome = ""
	return nil
}

func (w *Work) resumedApproval(c platform.Caller, r *pb.ChangeRecord, record any, now time.Time) {
	a := *record.(*ApprovalRequest)
	if a.State == "pending" && a.Level < len(a.Levels) {
		w.offer(c, r, a, now)
	}
}

func (w *Work) migrateApprovals(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if !c.Automation && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	var payload runtimeprotocol.WorkApprovalMigratePayload
	if json.Unmarshal(s.GetPayload(), &payload) != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	rulesByAction := make(map[string]runtimeprotocol.PackageWorkMigration, len(payload.Rules))
	for _, rule := range payload.Rules {
		if rule.Kind == "approval" || rule.Kind == "work" {
			rulesByAction[strings.TrimSpace(rule.From)] = rule
		}
	}
	if len(rulesByAction) == 0 {
		return func(*pb.ChangeRecord) {}, nil
	}
	domain, _ := json.Marshal([]any{"|", []any{"state", "=", "pending"}, []any{"state", "=", "suspended"}})
	active, _, err := platform.Find[ApprovalRequest](c, platform.Query{Domain: domain, Sort: []string{"id"}, Limit: 1000})
	if err != nil {
		return nil, err
	}
	type plannedApproval struct {
		req        ApprovalRequest
		policy     string
		taskName   string
		candidates []string
	}
	var planned []plannedApproval
	for _, a := range active {
		rule, ok := rulesByAction[a.Action]
		if !ok || rule.Policy == "keep" {
			continue
		}
		switch rule.Policy {
		case "rebind":
			targetAction := strings.TrimSpace(rule.To)
			app, declared, known := w.host.Action(targetAction)
			if !known {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Target approval action {action} is unavailable", targetAction)
			}
			held := &pb.Submission{}
			if protojson.Unmarshal([]byte(a.Submission), held) != nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Held submission for approval {id} is unreadable", a.ID)
			}
			if held.Schema == nil {
				held.Schema = &pb.SchemaRef{}
			}
			held.Schema.Name = targetAction
			rewritten, mErr := protojson.Marshal(held)
			if mErr != nil {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			release, refusal := w.host.ApprovalRelease(app, declared.Schema, held.GetTarget().GetType())
			if refusal != nil {
				return nil, refusal
			}
			a.App = app
			a.Action = declared.Schema
			a.Title = cmp.Or(declared.Title, targetAction)
			a.Submission = string(rewritten)
			a.Release = release
			if rule.Reason != "" {
				a.Outcome = rule.Reason
			}
			effectivePolicy := "rebind"
			var nextCandidates []string
			if declared.Approval != nil && len(declared.Approval.Levels) > 0 {
				requester, hasReq := w.host.Member(a.Requester)
				if !hasReq {
					requester = platform.Member{ID: a.Requester, Tenant: c.Tenant}
				}
				asker := w.host.Caller(c, requester, app)
				roleScope := app
				if typ := held.GetTarget().GetType(); strings.Contains(typ, ".") && platform.OwnerOfType(typ) == app {
					roleScope = typ
				}
				var rebuilt []ApprovalStep
				noApprovers := false
				for idx, level := range declared.Approval.Levels {
					if level.When != nil && !level.When(asker, held) {
						continue
					}
					approvers := slices.DeleteFunc(w.approvers(level, requester, roleScope, now), func(m string) bool { return m == requester.ID })
					if len(approvers) == 0 {
						noApprovers = true
						break
					}
					var prevApproved []string
					var prevDecided map[string]string
					if idx < len(a.Levels) && idx < a.Level {
						prevApproved = slices.Clone(a.Levels[idx].Approved)
						if a.Levels[idx].DecidedBy != nil {
							prevDecided = make(map[string]string, len(a.Levels[idx].DecidedBy))
							for k, v := range a.Levels[idx].DecidedBy {
								prevDecided[k] = v
							}
						}
					} else {
						prevApproved = []string{}
					}
					step := ApprovalStep{
						Title:     level.Title,
						Approvers: approvers,
						All:       level.All,
						Approved:  prevApproved,
						DecidedBy: prevDecided,
						Delegates: w.delegates(c, approvers, now),
					}
					step.Count = CountFor(step, level.All, w.PolicyCount(c, app, declared.Schema), len(approvers))
					if level.Due > 0 {
						step.Due = now.Add(level.Due)
					}
					if level.WorkingDays > 0 {
						cal := w.host.Calendar("member:"+requester.ID, now.UTC().Format(time.DateOnly))
						step.Due = cal.After(now, level.WorkingDays)
					}
					rebuilt = append(rebuilt, step)
				}
				if noApprovers {
					a.State = "suspended"
					a.Outcome = "Suspended during package upgrade: target approval role has no eligible holders"
					effectivePolicy = "suspend"
				} else if len(rebuilt) > 0 {
					a.Levels = rebuilt
					if a.Level >= len(a.Levels) {
						a.Level = len(a.Levels) - 1
					}
					nextCandidates = approvalCandidates(a.Levels[a.Level])
				}
			}
			planned = append(planned, plannedApproval{
				req:        a,
				policy:     effectivePolicy,
				taskName:   "Approve: " + a.Title + " " + a.Target,
				candidates: nextCandidates,
			})
		case "suspend":
			a.State = "suspended"
			a.Outcome = cmp.Or(rule.Reason, "Suspended during package upgrade")
			planned = append(planned, plannedApproval{req: a, policy: "suspend"})
		case "cancel":
			a.State = "withdrawn"
			a.Outcome = cmp.Or(rule.Reason, "Canceled during package upgrade")
			planned = append(planned, plannedApproval{req: a, policy: "cancel"})
		default:
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
	}
	return func(r *pb.ChangeRecord) {
		for _, item := range planned {
			if putErr := c.Put(r, item.req); putErr != nil {
				c.FailDecision(putErr)
				return
			}
			taskID := fmt.Sprintf("%s#%d", item.req.ID, item.req.Level+1)
			switch item.policy {
			case "rebind":
				if t, ok := platform.Get[WorkTask](c, taskID); ok && t.State == "open" {
					t.Title = item.taskName
					if len(item.candidates) > 0 {
						t.Candidates = item.candidates
						if t.Assignee != "" && !slices.Contains(item.candidates, t.Assignee) {
							t.Assignee = ""
						}
					}
					if putErr := c.Put(r, t); putErr != nil {
						c.FailDecision(putErr)
						return
					}
				}
			case "suspend", "cancel":
				w.close(c, r, item.req, item.req.Level, "canceled")
			}
		}
	}, nil
}
