package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/services"
)

func TestWorkbenchAgentControlHTTP(t *testing.T) {
	// Keep the Unix sockaddr within its platform limit even when TMPDIR is long.
	dir, err := os.MkdirTemp("/tmp", "apilot-agent-http-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	runtime, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	client := agentControlSocketClient(t, config.HTTPSocketPath(dir))
	request := func(method, path, body string, want int, dst any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://apilot"+workbenchPath+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, response.StatusCode, want)
		}
		if dst != nil {
			if err := json.NewDecoder(response.Body).Decode(dst); err != nil {
				t.Fatal(err)
			}
		}
	}
	info, err := os.Stat(config.HTTPSocketPath(dir))
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("host socket permissions: %v %v", info, err)
	}
	remote := services.NewRemote(runtime.SocketPath)
	_, err = remote.Call("workbench.task.import", common.WorkbenchImport{Tasks: []common.WorkbenchImportTask{{Key: "fixture", Title: "Synthetic task", State: "open"}}})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := remote.WorkbenchTasks(common.WorkbenchQuery{Connection: common.DefaultWorkbenchLocalID})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatalf("local fixture: %+v %v", tasks, err)
	}
	task := tasks.Items[0]
	var delegation workbenchResultID
	request(http.MethodPost, "/agent-delegations", `{"object_ids":["`+task.ID+`"]}`, http.StatusOK, &delegation)
	proposal := "/agent-delegations/" + delegation.ID + "/proposals/unknown-source"
	request(http.MethodPut, proposal, `{"actions":[{"object_id":"outside","state":"done"}]}`, http.StatusForbidden, nil)
	request(http.MethodPut, proposal, `{"actions":[{"object_id":"`+task.ID+`","state":"done"}]}`, http.StatusForbidden, nil)
	request(http.MethodGet, proposal, "", http.StatusNotFound, nil)
	receipt, err := remote.WriteWorkbenchTask(common.WorkbenchTaskWrite{RequestID: "manual-legacy", ConnectionID: task.ConnectionID,
		ConnectionVersion: task.ConnectionVersion, SourceObjectID: task.ID, TargetVersion: task.TargetVersion, State: "done"})
	if err != nil || receipt.SyncState != common.WorkbenchOperationConfirmed {
		t.Fatalf("legacy manual route: %+v %v", receipt, err)
	}
	t.Log("Unix API rejected out-of-delegation and unsupported writes; legacy manual Local write confirmed")
}

func agentControlSocketClient(t *testing.T, socket string) *http.Client {
	t.Helper()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}
