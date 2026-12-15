package packages

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
	build "platformserver/services/resources/authoring"
)

const (
	SchemaPackageMigrate        = protocol.SchemaPackageMigrate
	SchemaPackageMigrationState = protocol.SchemaPackageMigrationState
	migrationBatchLimit         = 64
)

type packageMigrationStatePayload struct {
	ID    string                          `json:"id"`
	Clear bool                            `json:"clear,omitempty"`
	State *protocol.PackageMigrationState `json:"state,omitempty"`
}

func TriggersMigration(schema string) bool {
	switch schema {
	case SchemaPackageUpgrade, SchemaPackageMigrate, SchemaPackageRollback:
		return true
	}
	return false
}

func (d *Owner) TenantID() string { return d.tenant }

func (d *Owner) SealedReboundDescriptor(id, version string) (platform.PackageDescriptor, bool) {
	held := d.packagesOf()[id]
	if held == nil {
		return platform.PackageDescriptor{}, false
	}
	artifact := ""
	if held.Version == version {
		artifact = held.Artifact
	} else {
		for _, ret := range held.Retained {
			if ret.Version == version {
				artifact = ret.Digest
				break
			}
		}
	}
	if artifact == "" {
		return platform.PackageDescriptor{}, false
	}
	desc, err := d.sealedPackageDescriptor(id, version, artifact)
	if err != nil {
		return platform.PackageDescriptor{}, false
	}
	if space := cmp.Or(held.Space, held.Namespace); space != "" && space != Space(desc) {
		if rebound, rErr := Rebind(desc, space); rErr == nil {
			desc = rebound
		}
	}
	return desc, true
}

func storedObjectIDs(store *records.Store, typ, afterCursor string) []string {
	if store == nil {
		return nil
	}
	store.Lock()
	defer store.Unlock()
	et := store.Type(typ)
	if et == nil {
		return nil
	}
	var ids []string
	for id, row := range et.Rows().All() {
		if row == nil || (afterCursor != "" && id <= afterCursor) {
			continue
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func preparationDescriptor(owner PreparationOwner, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), id, version string) (platform.PackageDescriptor, bool) {
	held := owner.InstalledPackages()[id]
	if held == nil {
		return platform.PackageDescriptor{}, false
	}
	bp, _, err := owner.PreparationBlueprint(id, version)
	if err != nil {
		return platform.PackageDescriptor{}, false
	}
	space := cmp.Or(held.Space, held.Namespace)
	desc := platform.PackageDescriptor{ID: id, Version: version, Namespace: space, Blueprint: &bp}
	if space != "" && space != Space(desc) {
		if rebound, rErr := Rebind(desc, space); rErr == nil {
			desc = rebound
		}
	}
	if complete != nil && desc.Blueprint != nil {
		if assets, cErr := complete(desc.Blueprint.Assets); cErr == nil {
			cp := *desc.Blueprint
			cp.Assets = assets
			desc.Blueprint = &cp
		}
	}
	return desc, true
}

func RunPendingPackageMigration(
	tenantID string,
	m platform.Member,
	trigger *pb.Submission,
	triggerReceipt *pb.ChangeRecord,
	now time.Time,
	withStore func(func(*records.Store)),
	owner PreparationOwner,
	complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error),
	submit func(platform.Member, *pb.Submission, time.Time) (*pb.ChangeRecord, *platform.Error),
) {
	if owner == nil || withStore == nil || submit == nil || trigger == nil {
		return
	}
	var req struct {
		ID        string                    `json:"id"`
		Overrides map[string]map[string]any `json:"overrides"`
	}
	_ = json.Unmarshal(trigger.GetPayload(), &req)
	pkgID := cmp.Or(req.ID, trigger.GetTarget().GetId())
	if pkgID == "" {
		return
	}
	held := owner.InstalledPackages()[pkgID]
	if held == nil || held.Migration == nil {
		return
	}
	mig := *held.Migration
	runTag := cmp.Or(triggerReceipt.GetChangeId(), mig.BaseChange, pkgID)
	subSeq := 0
	send := func(authority, schema, targetType, targetID string, payload any) *platform.Error {
		subSeq++
		sub := &pb.Submission{
			TenantId:       tenantID,
			PrincipalId:    m.ID,
			Authority:      authority,
			IdempotencyKey: fmt.Sprintf("pkgmig:%s:%s:%d", pkgID, runTag, subSeq),
			Target:         &pb.EntityRef{Type: targetType, Id: targetID},
			Schema:         &pb.SchemaRef{Name: schema, Version: 1},
			Payload:        platform.Raw(payload),
		}
		_, refusal := submit(m, sub, now)
		return refusal
	}
	saveState := func(clear bool, next *protocol.PackageMigrationState) {
		_ = send("platform", SchemaPackageMigrationState, protocol.PackageType, pkgID, packageMigrationStatePayload{
			ID:    pkgID,
			Clear: clear,
			State: next,
		})
	}

	loadPair := func() (fromDesc, toDesc platform.PackageDescriptor, ok1, ok2 bool) {
		withStore(func(*records.Store) {
			fromDesc, ok1 = preparationDescriptor(owner, complete, pkgID, mig.From)
			toDesc, ok2 = preparationDescriptor(owner, complete, pkgID, mig.To)
		})
		return
	}

	if mig.Status == "rolling_back" {
		fromDesc, toDesc, ok1, ok2 := loadPair()
		if ok1 && ok2 {
			if cov, err := packagedesc.AnalyzeUpgradeMigrations(&fromDesc, toDesc); err == nil {
				seen := map[string]bool{}
				var objects []string
				for _, step := range cov.Chain {
					for _, om := range step.Objects {
						obj := strings.TrimSpace(om.Object)
						if obj != "" && !seen[obj] {
							seen[obj] = true
							objects = append(objects, obj)
						}
					}
				}
				for _, obj := range objects {
					var ids []string
					withStore(func(s *records.Store) { ids = storedObjectIDs(s, obj, "") })
					for chunk := range slices.Chunk(ids, migrationBatchLimit) {
						_ = send(build.ID, protocol.SchemaBuildPackageMigrate, build.ObjectType, obj, protocol.BuildPackageMigratePayload{
							Package:    pkgID,
							Object:     obj,
							Mode:       "rollback",
							BaseChange: mig.BaseChange,
							StartedAt:  mig.StartedAt,
							RecordIDs:  chunk,
						})
					}
				}
			}
		}
		saveState(true, nil)
		return
	}

	if mig.Status != "running" {
		return
	}
	fromDesc, toDesc, ok1, ok2 := loadPair()
	if !ok1 || !ok2 {
		checkpoint := mig
		checkpoint.Status = "checkpointed"
		checkpoint.Problem = "sealed package artifacts for migration chain are unavailable"
		saveState(false, &checkpoint)
		return
	}
	cov, err := packagedesc.AnalyzeUpgradeMigrations(&fromDesc, toDesc)
	if err != nil || len(cov.Problems) > 0 {
		checkpoint := mig
		checkpoint.Status = "checkpointed"
		if err != nil {
			checkpoint.Problem = err.Error()
		} else {
			checkpoint.Problem = strings.Join(cov.Problems, "; ")
		}
		saveState(false, &checkpoint)
		return
	}
	if len(cov.Chain) == 0 {
		done := mig
		done.Status = "completed"
		done.WorkDone = true
		saveState(false, &done)
		return
	}

	seenObj := map[string]bool{}
	var objects []string
	for _, step := range cov.Chain {
		for _, om := range step.Objects {
			obj := strings.TrimSpace(om.Object)
			if obj != "" && !seenObj[obj] {
				seenObj[obj] = true
				objects = append(objects, obj)
			}
		}
	}

	cursor := mig.Cursor
	migratedCount := mig.Migrated
	for i := mig.ObjectIndex; i < len(objects); i++ {
		obj := objects[i]
		startAfter := ""
		if i == mig.ObjectIndex {
			startAfter = cursor
		} else {
			cursor = ""
		}
		var ids []string
		withStore(func(s *records.Store) { ids = storedObjectIDs(s, obj, startAfter) })
		for chunk := range slices.Chunk(ids, migrationBatchLimit) {
			batchPayload := protocol.BuildPackageMigratePayload{
				Package:      pkgID,
				Object:       obj,
				Mode:         "forward",
				BaseChange:   mig.BaseChange,
				StartedAt:    mig.StartedAt,
				PriorFields:  cov.PriorObjectFields[obj],
				TargetFields: cov.TargetObjectFields[obj],
				Chain:        cov.Chain,
				RecordIDs:    chunk,
				Overrides:    req.Overrides,
			}
			refusal := send(build.ID, protocol.SchemaBuildPackageMigrate, build.ObjectType, obj, batchPayload)
			if refusal == nil {
				cursor = chunk[len(chunk)-1]
				migratedCount += len(chunk)
				continue
			}
			if len(chunk) == 1 {
				checkpoint := mig
				checkpoint.Status = "checkpointed"
				checkpoint.ObjectIndex = i
				checkpoint.Cursor = cursor
				checkpoint.Migrated = migratedCount
				checkpoint.FailedRecord = obj + "/" + chunk[0]
				checkpoint.Problem = cmp.Or(refusal.Message, refusal.Error())
				saveState(false, &checkpoint)
				return
			}
			// Fall back to single-record commits to stop at the exact failing record checkpoint.
			for _, singleID := range chunk {
				singlePayload := batchPayload
				singlePayload.RecordIDs = []string{singleID}
				sRefusal := send(build.ID, protocol.SchemaBuildPackageMigrate, build.ObjectType, obj, singlePayload)
				if sRefusal == nil {
					cursor = singleID
					migratedCount++
					continue
				}
				checkpoint := mig
				checkpoint.Status = "checkpointed"
				checkpoint.ObjectIndex = i
				checkpoint.Cursor = cursor
				checkpoint.Migrated = migratedCount
				checkpoint.FailedRecord = obj + "/" + singleID
				checkpoint.Problem = cmp.Or(sRefusal.Message, sRefusal.Error())
				saveState(false, &checkpoint)
				return
			}
		}
	}

	if !mig.WorkDone {
		type workKey struct{ kind, from string }
		var workOrder []workKey
		workMap := map[workKey]protocol.PackageWorkMigration{}
		for _, step := range cov.Chain {
			for _, wm := range step.Work {
				k := workKey{strings.TrimSpace(wm.Kind), strings.TrimSpace(wm.From)}
				if _, seen := workMap[k]; !seen {
					workOrder = append(workOrder, k)
				}
				workMap[k] = wm
			}
		}

		var approvalRules []protocol.PackageWorkMigration
		var flowRules []protocol.PackageWorkMigration
		for _, k := range workOrder {
			wm := workMap[k]
			switch k.kind {
			case "approval", "work":
				approvalRules = append(approvalRules, wm)
			case "flow":
				flowRules = append(flowRules, wm)
			}
		}

		if len(approvalRules) > 0 {
			if refusal := send(protocol.WorkApp, protocol.SchemaWorkApprovalMigrate, protocol.WorkApprovalType, pkgID, protocol.WorkApprovalMigratePayload{
				Package: pkgID,
				Rules:   approvalRules,
			}); refusal != nil {
				checkpoint := mig
				checkpoint.Status = "checkpointed"
				checkpoint.ObjectIndex = len(objects)
				checkpoint.Cursor = ""
				checkpoint.Migrated = migratedCount
				checkpoint.FailedRecord = protocol.WorkApprovalType + "/" + pkgID
				checkpoint.Problem = cmp.Or(refusal.Message, refusal.Error())
				saveState(false, &checkpoint)
				return
			}
		}

		if len(flowRules) > 0 {
			var procs []protocol.Process
			var instances []protocol.FlowInstance
			withStore(func(s *records.Store) {
				s.Lock()
				defer s.Unlock()
				if et := s.Type(protocol.ProcessType); et != nil {
					for _, row := range et.Rows().All() {
						if row == nil {
							continue
						}
						switch p := row.Value.Interface().(type) {
						case protocol.Process:
							procs = append(procs, p)
						}
					}
				}
				if et := s.Type(protocol.FlowInstanceType); et != nil {
					for _, row := range et.Rows().All() {
						if row == nil {
							continue
						}
						switch inst := row.Value.Interface().(type) {
						case protocol.FlowInstance:
							if !slices.Contains([]string{"done", "compensated", "canceled"}, inst.State) {
								instances = append(instances, inst)
							}
						}
					}
				}
			})
			slices.SortFunc(procs, func(a, b protocol.Process) int { return strings.Compare(a.ID, b.ID) })
			slices.SortFunc(instances, func(a, b protocol.FlowInstance) int { return strings.Compare(a.ID, b.ID) })

			for _, wm := range flowRules {
				switch wm.Policy {
				case "suspend", "cancel":
					for _, proc := range procs {
						if !proc.Archived && !proc.Paused && proc.State == "published" && flowNameMatches(proc.Name, wm.From, toDesc.Namespace) {
							_ = send(build.ID, protocol.ProcessType+".pause", protocol.ProcessType, proc.ID, map[string]any{
								"reason": cmp.Or(wm.Reason, "Suspended during package upgrade"),
							})
						}
					}
					for _, inst := range instances {
						if flowNameMatches(inst.Flow, wm.From, toDesc.Namespace) {
							_ = send(protocol.FlowApp, "flow.instance.cancel", protocol.FlowInstanceType, inst.ID, map[string]any{})
						}
					}
				case "rebind":
					for _, inst := range instances {
						if flowNameMatches(inst.Flow, wm.From, toDesc.Namespace) && flowNameMatches(inst.Flow, wm.To, toDesc.Namespace) {
							_ = send(protocol.FlowApp, "flow.instance.move", protocol.FlowInstanceType, inst.ID, map[string]any{})
						}
					}
				}
			}
		}
	}

	done := mig
	done.Status = "completed"
	done.ObjectIndex = len(objects)
	done.Cursor = ""
	done.Migrated = migratedCount
	done.WorkDone = true
	done.FailedRecord = ""
	done.Problem = ""
	saveState(false, &done)
}
