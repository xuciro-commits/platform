package work

import (
	"cmp"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

func taskItem(task InboxItemTask) InboxListItem {
	item := InboxListItem{ID: task.ID, Kind: "task", Title: cmp.Or(strings.TrimSpace(task.Title), task.Ref, task.ID),
		Body: task.Body, Ref: task.Ref, From: cmp.Or(task.Created.By, task.App), SourceApp: task.App,
		Intent: "task", At: task.Changed.At, Open: task.State == "open", Task: &task}
	if task.Dispatch != nil {
		if task.Queue == directQueue {
			item.Delivery, item.Unread, item.At = "direct", item.Open && !task.Withheld, task.Created.At
		} else if task.Assignee != "" {
			item.Delivery = "claimed"
		}
	}
	return item
}

func directWorkItem(item InboxListItem) bool {
	return item.Intent == "task" && item.Delivery == "direct"
}

func routeSearch(item InboxListItem) string {
	if item.Task == nil || item.Task.Dispatch == nil {
		return ""
	}
	d := item.Task.Dispatch
	return strings.Join([]string{d.Member, d.Role, d.Unit, d.Structure, d.Cause, item.Task.Assignee}, " ")
}

func (s InboxSources) dispatchItems(tab string) ([]InboxListItem, *platform.Error) {
	raw, err := s.Read("work-" + tab)
	if err != nil {
		return nil, err
	}
	items := []InboxListItem{}
	if tab == "available" {
		tasks, refusal := inboxDecode[[]InboxItemTask](raw)
		if refusal != nil {
			return nil, refusal
		}
		for _, task := range tasks {
			item := taskItem(task)
			item.Intent, item.Delivery = tab, "pool"
			item.At = task.Created.At
			items = append(items, item)
		}
	} else {
		rows, refusal := inboxDecode[[]RoutingRow](raw)
		if refusal != nil {
			return nil, refusal
		}
		for _, row := range rows {
			item := taskItem(InboxItemTask{WorkTask: row.Task.workTask()})
			item.Intent, item.Delivery, item.RouteReason, item.Unread = tab, row.Outcome, row.Reason, false
			items = append(items, item)
		}
	}
	return items, nil
}

func (s InboxSources) Summary(admit *platform.Error, allowed bool, notices []platform.Notification) (InboxSummary, *platform.Error) {
	if admit != nil {
		return InboxSummary{}, admit
	}
	if !allowed {
		return InboxSummary{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	out := SummaryFor(s.Store, s.Member, notices, s.Now)
	if s.ForModel {
		return out, nil
	}
	raw, err := s.Read("work-direct")
	if err != nil {
		return InboxSummary{}, err
	}
	tasks, err := inboxDecode[[]InboxItemTask](raw)
	if err != nil {
		return InboxSummary{}, err
	}
	state, hasState := inboxStateFromStore(s.Store, s.Member)
	byKey := inboxStateMap(state)
	for _, t := range tasks {
		item := taskItem(t)
		applyItemTriage(&item, state, byKey, hasState, s.Now)
		if item.Unread {
			out.Unread++
		}
	}
	return out, nil
}
