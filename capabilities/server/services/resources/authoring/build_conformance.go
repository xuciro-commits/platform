package authoring

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	dataowner "platformserver/services/data"
)

type CheckEnvironment struct {
	Connection      func(dataowner.Connection) (dataowner.ConnectionCheck, error)
	Credential      func(name, consumer, address string) ([]byte, bool)
	CredentialValue func(name, consumer, address string) ([]byte, bool)
	Send            func(*http.Request, bool) (*http.Response, error)
}

type PendingCheck struct {
	connection     *dataowner.Connection
	setup          ConnectorSetup
	contract       protocol.ProtocolContract
	implementation protocol.ProtocolImplementation
}

func (b *Build) PendingChecks(c platform.Caller) ([]PendingCheck, *platform.Error) {
	requested := platform.Query{Domain: json.RawMessage(`[["requested","=",true]]`), Sort: []string{"id"}, Limit: 50}
	connections, _, refusal := platform.Find[dataowner.Connection](c, requested)
	if refusal != nil {
		return nil, refusal
	}
	out := make([]PendingCheck, 0, len(connections))
	for i := range connections {
		out = append(out, PendingCheck{connection: &connections[i]})
	}
	requested.Limit = 20
	setups, _, refusal := platform.Find[ConnectorSetup](c, requested)
	for _, setup := range setups {
		if contract, implementation, found := b.ConnectorParts(setup.Implementation); found {
			out = append(out, PendingCheck{setup: setup, contract: contract, implementation: implementation})
		}
	}
	return out, refusal
}

func (p PendingCheck) Run(tenant string, caller platform.Member, env CheckEnvironment, now time.Time) *pb.Submission {
	if p.connection != nil {
		check, err := env.Connection(*p.connection)
		return dataowner.ConnectionCheckSubmission(tenant, ID, caller, *p.connection, check, err, now)
	}
	var credential []byte
	allowed := false
	if p.setup.Secret != "" {
		resolve := env.Credential
		if p.setup.Auth != "" {
			resolve = env.CredentialValue
		}
		credential, allowed = resolve(p.setup.Secret, "implementation/"+p.setup.Implementation, p.setup.Address)
	}
	key := fmt.Sprintf("conformance:%s:%s:%d", tenant, p.setup.ID, p.setup.Revision)
	run := protocol.ConformanceRun{At: now, Passed: len(p.contract.Tests) > 0, Cases: []protocol.ConformanceCase{}}
	for _, test := range p.contract.Tests {
		outcome := conformanceCase(p.implementation, p.setup, test, credential, allowed, env.Send, key+":"+test.Name)
		run.Passed = run.Passed && outcome.OK
		run.Cases = append(run.Cases, outcome)
	}
	run.Fingerprint = connectorSetupFingerprint(p.contract, p.implementation, p.setup)
	return ConnectorTestedSubmission(tenant, caller, p.setup, run)
}

func conformanceCase(i protocol.ProtocolImplementation, setup ConnectorSetup, test protocol.ContractTest, credential []byte, allowed bool,
	send func(*http.Request, bool) (*http.Response, error), key string) protocol.ConformanceCase {
	out := protocol.ConformanceCase{Name: test.Name}
	at := slices.IndexFunc(i.Requests, func(r protocol.ImplementationRequest) bool { return r.Action == test.Action })
	if at < 0 || !slices.Contains(i.Origins, protocol.ConnectorOrigin(setup.Address)) {
		out.Detail = "the connector has no request for " + test.Action + " at " + setup.Address
		return out
	}
	request, err := connectorWriteback(i, setup, i.Requests[at], test.Payload)
	if err != nil {
		out.Detail = err.Error()
		return out
	}
	if (connectorCredentialKind(i, setup) != "" || request.Secret != "") && !allowed {
		out.Detail = "the credential is missing, or its allowed uses do not include this connector at " + setup.Address
		return out
	}
	req, err := request.HTTPRequest(key, credential)
	if err != nil {
		out.Detail = err.Error()
		return out
	}
	resp, err := send(req, request.AllowPrivate)
	if err != nil {
		out.Detail = "The connector did not answer"
		return out
	}
	defer resp.Body.Close()
	answer, readErr := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if readErr != nil || len(answer) > 64<<10 {
		out.Detail = "The connector answer is incomplete or too large"
		return out
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		out.Detail = fmt.Sprintf("answered %d", resp.StatusCode)
		return out
	}
	if len(test.Expect) > 0 {
		var fields map[string]json.RawMessage
		if json.Unmarshal(answer, &fields) != nil {
			out.Detail = "the answer is not a JSON object"
			return out
		}
		var missing []string
		for _, field := range test.Expect {
			if _, found := fields[field]; !found {
				missing = append(missing, field)
			}
		}
		if len(missing) > 0 {
			out.Detail = "the answer has no " + strings.Join(missing, ", ")
			return out
		}
	}
	out.OK = true
	return out
}
