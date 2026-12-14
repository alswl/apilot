package services

import (
	"context"
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchAgentControlVault(t *testing.T) {
	ctx := context.Background()
	vault, profile := t.TempDir(), t.TempDir()
	note := filepath.Join(vault, "tasks.md")
	if err := os.WriteFile(note, []byte("- [ ] First 🆔 first\n- [ ] Second 🆔 second\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	bridge := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/vault/")
		if name != "tasks.md" && !(r.Method == http.MethodGet && strings.HasPrefix(name, "apilot-bridge-check-") && filepath.Base(name) == name) {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(filepath.Join(vault, name))
		if err != nil {
			w.WriteHeader(500)
			return
		}
		tag := fmt.Sprintf("\"%x\"", sha256.Sum256(body))
		if r.Method == http.MethodGet {
			w.Header().Set("X-Apilot-Conditional-Write", "vault-process-v1")
			w.Header().Set("ETag", tag)
			_, _ = w.Write(body)
			return
		}
		if r.Header.Get("If-Match") != tag {
			w.WriteHeader(412)
			return
		}
		body, err = io.ReadAll(r.Body)
		if err != nil || os.WriteFile(note, body, 0600) != nil {
			w.WriteHeader(500)
			return
		}
		writes.Add(1)
		w.WriteHeader(204)
	}))
	defer bridge.Close()
	s, err := openService(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: bridge.Certificate().Raw})
	enabled := true
	conn, err := s.ConfigureWorkbench(common.WorkbenchConnection{Kind: common.WorkbenchObsidianTasks, Name: "Synthetic vault", Vault: vault},
		common.WorkbenchBridgeInput{Endpoint: bridge.URL, Token: "synthetic", Certificate: string(cert), WriteEnabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	var first, second string
	wait := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if check() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("timed out waiting for source observation")
	}
	wait(func() bool {
		page, err := s.WorkbenchTasks(common.WorkbenchQuery{Connection: conn})
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range page.Items {
			switch task.NativeID {
			case "first":
				first = task.ID
			case "second":
				second = task.ID
			}
		}
		return first != "" && second != ""
	})
	delegation, err := s.CreateWorkbenchAgentDelegation([]string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.WorkbenchAgentAccess(delegation)
	if err != nil {
		t.Fatal(err)
	}
	actions := func(id, state string) []common.WorkbenchAgentStateAction {
		return []common.WorkbenchAgentStateAction{{ObjectID: id, State: state}}
	}
	p, err := agent.Propose(ctx, "first", actions(first, "done"))
	if err != nil || p.Proposal.Impact != "low" {
		t.Fatalf("first: %+v %v", p, err)
	}
	result := func(id, status string) common.WorkbenchAgentControlResult {
		t.Helper()
		var r common.WorkbenchAgentControlResult
		wait(func() bool {
			var err error
			r, err = s.WorkbenchAgentProposal(delegation, id)
			if err != nil {
				t.Fatal(err)
			}
			return r.Outcomes[0].Status == status
		})
		return r
	}
	confirmed := result("first", "succeeded")
	assertNote := func(count int32, snippet string) {
		t.Helper()
		b, err := os.ReadFile(note)
		if err != nil || writes.Load() != count || !strings.Contains(string(b), snippet) {
			t.Fatalf("readback: %s writes=%d err=%v", b, writes.Load(), err)
		}
	}
	assertNote(1, "- [x] First")
	repeat, err := agent.Propose(ctx, "first", actions(first, "done"))
	if err != nil || repeat.Outcomes[0].RequestID != confirmed.Outcomes[0].RequestID {
		t.Fatalf("replay: %+v %v", repeat, err)
	}
	p, err = agent.Propose(ctx, "second", actions(second, "done"))
	if err != nil || p.Proposal.Status != agentReview || p.Proposal.CumulativeWrites != 2 {
		t.Fatalf("cumulative: %+v %v", p, err)
	}
	cancelled, err := s.DecideWorkbenchAgentProposal(ctx, delegation, "second", p.Proposal.Digest, false)
	if err != nil || cancelled.Proposal.Status != agentCancelled {
		t.Fatalf("cancel: %+v %v", cancelled, err)
	}
	if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "second", p.Proposal.Digest, true); err == nil {
		t.Fatal("cancelled proposal later approved")
	}
	assertNote(1, "- [ ] Second")
	t.Log("isolated vault: complete and independent disk readback; second write required review; cancelled with zero additional mutations")
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = openService(profile)
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.WorkbenchAgentProposal(delegation, "second")
	if err != nil || p.Proposal.Status != agentCancelled {
		t.Fatalf("durable cancellation: %+v %v", p, err)
	}
	recovery, err := s.RecoverWorkbenchAgentItem(ctx, delegation, "first", confirmed.Outcomes[0].RequestID, "restore")
	if err != nil || recovery.Proposal.Status != agentReview {
		t.Fatalf("recovery proposal: %+v %v", recovery, err)
	}
	if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "restore", recovery.Proposal.Digest, true); err != nil {
		t.Fatal(err)
	}
	result("restore", "succeeded")
	assertNote(2, "- [ ] First")
	t.Log("reopened through newly approved recovery after service restart; independent disk readback verified")
	agent, err = s.WorkbenchAgentAccess(delegation)
	if err != nil {
		t.Fatal(err)
	}
	p, err = agent.Propose(ctx, "policy", []common.WorkbenchAgentStateAction{{ObjectID: first, State: "done"}, {ObjectID: second, State: "done"}})
	if err != nil {
		t.Fatal(err)
	}
	narrowed, err := s.ReviseWorkbenchAgentProposal(ctx, delegation, "policy", p.Proposal.Digest, actions(second, "done"))
	if err != nil || narrowed.Proposal.Revision != 2 || narrowed.Proposal.Status != agentReview {
		t.Fatalf("narrow: %+v %v", narrowed, err)
	}
	if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "policy", p.Proposal.Digest, true); err == nil {
		t.Fatal("superseded digest approved")
	}
	db, err := s.agentControlStore()
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := db.WorkbenchAgentControl(delegation)
	if err != nil {
		t.Fatal(err)
	}
	i := findAgentControlProposal(ledger, "policy")
	ledger.Proposals[i].ExpiresAt = time.Now().Add(-time.Minute)
	if err = db.SaveWorkbenchAgentControl(ledger); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "policy", narrowed.Proposal.Digest, true); err == nil {
		t.Fatal("expired digest approved")
	}
	assertNote(2, "- [ ] Second")
	fresh, err := s.ReviseWorkbenchAgentProposal(ctx, delegation, "policy", narrowed.Proposal.Digest, actions(second, "done"))
	if err != nil {
		t.Fatal(err)
	}
	type decision struct {
		approve bool
		err     error
	}
	decisions := make(chan decision, 2)
	start := make(chan struct{})
	for _, approve := range []bool{true, false} {
		go func() {
			<-start
			_, err := s.DecideWorkbenchAgentProposal(ctx, delegation, "policy", fresh.Proposal.Digest, approve)
			decisions <- decision{approve, err}
		}()
	}
	close(start)
	left, right := <-decisions, <-decisions
	if (left.err == nil) == (right.err == nil) {
		t.Fatalf("expected one decision winner: %+v %+v", left, right)
	}
	if left.approve && left.err == nil || right.approve && right.err == nil {
		result("policy", "succeeded")
		assertNote(3, "- [x] Second")
	} else {
		assertNote(2, "- [ ] Second")
	}
	t.Log("new digest after narrowing, expired approval rejected, approve/cancel had exactly one winner")
	// Simulate a stop after the durable grant and before original-operation admission.
	p, err = agent.Propose(ctx, "restart", actions(first, "done"))
	if err != nil {
		t.Fatal(err)
	}
	ledger, err = db.WorkbenchAgentControl(delegation)
	if err != nil {
		t.Fatal(err)
	}
	i = findAgentControlProposal(ledger, "restart")
	ledger.Proposals[i].Status, ledger.Proposals[i].Decision = agentGranted, "host_confirmed"
	now := time.Now().UTC()
	ledger.Proposals[i].DecidedAt = &now
	wantWrites := writes.Load() + 1
	if err = db.SaveWorkbenchAgentControl(ledger); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = openService(profile)
	if err != nil {
		t.Fatal(err)
	}
	restarted := result("restart", "succeeded")
	if restarted.Outcomes[0].RequestID != p.Proposal.Items[0].RequestID {
		t.Fatal("request ID changed across restart")
	}
	assertNote(wantWrites, "- [x] First")
	t.Log("durable grant resumed after simulated interruption without changing request ID")
	data, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "- [x] First", "- [x] Renamed first", 1)
	if changed == string(data) {
		t.Fatal("fixture did not contain completed first task")
	}
	if err = os.WriteFile(note, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunWorkbenchSync(conn); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		task, err := s.WorkbenchTask(first)
		return err == nil && strings.Contains(task.Title, "Renamed first")
	})
	drift, err := s.RecoverWorkbenchAgentItem(ctx, delegation, "restart", restarted.Outcomes[0].RequestID, "drift-recovery")
	if err != nil || drift.Proposal.Status != agentReview || !strings.Contains(drift.Proposal.Reason, "Source changed") {
		t.Fatalf("drift should appear in a new recovery review: %+v %v", drift, err)
	}
	assertNote(wantWrites, "- [x] Renamed first")
	t.Log("changed source produced a new recovery review and no additional write")

	t.Run("StaleCumulativeReview", func(t *testing.T) {
		agent, err := s.WorkbenchAgentAccess(delegation)
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.WorkbenchTask(second)
		if err != nil {
			t.Fatal(err)
		}
		next := "done"
		if task.State == "done" {
			next = "open"
		}
		before := writes.Load()
		old, err := agent.Propose(ctx, "early-review", actions(first, "open"))
		if err != nil {
			t.Fatal(err)
		}
		later, err := agent.Propose(ctx, "later-review", actions(second, next))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "later-review", later.Proposal.Digest, true); err != nil {
			t.Fatal(err)
		}
		result("later-review", "succeeded")
		stale, err := s.WorkbenchAgentProposal(delegation, "early-review")
		if err != nil || !stale.Proposal.ReviewStale || stale.Proposal.Digest != old.Proposal.Digest {
			t.Fatalf("stale review must be visible and revisable: %+v %v", stale, err)
		}
		if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "early-review", old.Proposal.Digest, true); err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
			t.Fatalf("stale cumulative scope must be rejected after grant: %v", err)
		}
		assertNote(before+1, "- [x] Renamed first")
		fresh, err := s.ReviseWorkbenchAgentProposal(ctx, delegation, "early-review", old.Proposal.Digest, actions(first, "open"))
		if err != nil || fresh.Proposal.CumulativeWrites <= old.Proposal.CumulativeWrites || fresh.Proposal.Digest == old.Proposal.Digest {
			t.Fatalf("revision: %+v %v", fresh, err)
		}
		assertNote(before+1, "- [x] Renamed first")
		if _, err = s.DecideWorkbenchAgentProposal(ctx, delegation, "early-review", fresh.Proposal.Digest, true); err != nil {
			t.Fatal(err)
		}
		result("early-review", "succeeded")
		assertNote(before+2, "- [ ] Renamed first")
	})

}
