// Offline mirror of fixture.json for file:// browsers.
const fixture = {
  "sources": [
    {
      "id": "local",
      "name": "Release Ops",
      "kind": "Local",
      "scope": "Apilot workspace",
      "writable": true,
      "lastSync": "Today, 10:24",
      "health": "ok"
    },
    {
      "id": "obsidian",
      "name": "Planning QA",
      "kind": "Obsidian",
      "scope": "Work / Release",
      "writable": false,
      "lastSync": "Today, 10:18",
      "health": "ok"
    },
    {
      "id": "github",
      "name": "apilot/macos",
      "kind": "GitHub",
      "scope": "apilot/macos",
      "writable": true,
      "lastSync": "Today, 10:21",
      "health": "ok"
    },
    {
      "id": "probe",
      "name": "Sync Probe",
      "kind": "Obsidian",
      "scope": "QA Vault / Checks",
      "writable": false,
      "lastSync": "Yesterday, 16:42",
      "health": "error",
      "error": "Apilot couldn’t find the QA Vault folder."
    },
    {
      "id": "tools",
      "name": "apilot/connectors",
      "kind": "GitHub",
      "scope": "apilot/connectors",
      "writable": true,
      "lastSync": "Today, 10:23",
      "health": "ok"
    }
  ],
  "views": [
    {
      "id": "rollout",
      "name": "QA Rollout",
      "query": "Rollout",
      "status": "",
      "source": "",
      "tag": "",
      "layout": "table",
      "draftExample": {
        "layout": "board"
      }
    },
    {
      "id": "review",
      "name": "Needs review",
      "query": "",
      "status": "",
      "source": "",
      "tag": "review",
      "layout": "table"
    },
    {
      "id": "week",
      "name": "This week",
      "query": "",
      "status": "",
      "source": "",
      "tag": "this-week",
      "layout": "table"
    }
  ],
  "tasks": [
    {
      "id": "g104",
      "title": "Review Rollout checklist before publishing",
      "status": "doing",
      "source": "github",
      "reference": 104,
      "due": "Dec 11",
      "tags": [
        "review",
        "this-week"
      ],
      "body": "Compare the release checklist against the signed macOS candidate. Confirm the download, the first launch, and the update path."
    },
    {
      "id": "g107",
      "title": "Rollout: test first launch with an existing workspace",
      "status": "todo",
      "source": "github",
      "reference": 107,
      "due": "Dec 11",
      "tags": [
        "this-week"
      ],
      "body": "Start from a workspace with saved views and local tasks. Check that opening the updated app restores the workspace."
    },
    {
      "id": "o01",
      "title": "Rollout Alpha: check the manual sign-off checklist",
      "status": "todo",
      "source": "obsidian",
      "reference": "Work/Release/tasks.md",
      "due": "Dec 12",
      "tags": [
        "review",
        "this-week"
      ],
      "body": "Read the QA notes and check which release steps require a manual sign-off."
    },
    {
      "id": "l01",
      "title": "Rollout: prepare the release notes",
      "status": "todo",
      "source": "local",
      "reference": null,
      "due": "Dec 12",
      "tags": [
        "this-week"
      ],
      "body": "Summarize the user-facing changes and add a short section for known limitations."
    },
    {
      "id": "p02",
      "title": "Rollout: confirm the connector recovery path",
      "status": "todo",
      "source": "probe",
      "reference": "Checks/recovery.md",
      "due": null,
      "tags": [
        "review"
      ],
      "body": "Move the test vault, check the sync error, then restore it and verify the task count."
    },
    {
      "id": "g112",
      "title": "Keep the selected task when the window narrows",
      "status": "doing",
      "source": "github",
      "reference": 112,
      "due": "Dec 13",
      "tags": [
        "this-week"
      ],
      "body": "Open a task in a wide window, resize it, and check whether the same task stays open."
    },
    {
      "id": "l02",
      "title": "Rollout: verify the signing receipt",
      "status": "done",
      "source": "local",
      "reference": null,
      "due": null,
      "tags": [],
      "body": "Signing receipt and package checksums have been recorded."
    },
    {
      "id": "o03",
      "title": "Rollout Closed",
      "status": "done",
      "source": "obsidian",
      "reference": "Work/Release/tasks.md",
      "due": null,
      "tags": [
        "review"
      ],
      "body": "This checklist was closed after the first dry run."
    },
    {
      "id": "l03",
      "title": "Rollout: verify the localized menu labels",
      "status": "todo",
      "source": "local",
      "reference": null,
      "due": null,
      "tags": [],
      "body": "Run through the menu labels in English and Simplified Chinese."
    },
    {
      "id": "g124",
      "title": "Rollout: verify the release download from a clean Mac",
      "status": "todo",
      "source": "github",
      "reference": 124,
      "due": null,
      "tags": [],
      "body": "Use the signed archive and a clean local profile."
    },
    {
      "id": "l04",
      "title": "Archive the previous release checklist",
      "status": "done",
      "source": "local",
      "reference": null,
      "due": null,
      "tags": [],
      "body": "Keep the historical release record available."
    },
    {
      "id": "o04",
      "title": "核对长标题任务在紧凑窗口中是否完整显示，并确认从详情返回后仍能看到原来的筛选条件、分页、来源和选中任务",
      "status": "todo",
      "source": "obsidian",
      "reference": "Work/Release/zh.md",
      "due": null,
      "tags": [],
      "body": "打开任务后核对完整标题，并返回之前的选区。"
    },
    {
      "id": "l05",
      "title": "Rollout: confirm migration of saved views",
      "status": "doing",
      "source": "local",
      "reference": null,
      "due": null,
      "tags": [],
      "body": "Load saved fixtures from the previous release and compare their query and layout."
    },
    {
      "id": "g130",
      "title": "Rollout: update the connector setup guide",
      "status": "todo",
      "source": "github",
      "reference": 130,
      "due": null,
      "tags": [],
      "body": "Show the source selector and the result of a successful first sync."
    },
    {
      "id": "l06",
      "title": "Rollout: check keyboard navigation in the inspector",
      "status": "todo",
      "source": "local",
      "reference": null,
      "due": null,
      "tags": [],
      "body": "Use Return to open, Escape to close, and confirm focus returns to the selected task."
    },
    {
      "id": "o05",
      "title": "Collect UI review notes",
      "status": "todo",
      "source": "obsidian",
      "reference": "Work/Release/notes.md",
      "due": null,
      "tags": [],
      "body": "Collect screenshot feedback for the next design discussion."
    }
  ],
  "changes": [
    {
      "id": "pr-mac-42",
      "repo": "apilot/macos",
      "number": 42,
      "title": "Keep the selected task when the window narrows",
      "reason": "Review requested today at 09:42",
      "taskId": "g112",
      "source": "github"
    },
    {
      "id": "pr-tools-42",
      "repo": "apilot/connectors",
      "number": 42,
      "title": "Show the last successful sync on a failed connection",
      "reason": "Updated today at 10:06",
      "taskId": "p02",
      "source": "tools"
    }
  ],
  "schedules": [
    {
      "id": "release-notes",
      "name": "Verify release notes",
      "cadence": "Weekdays at 09:00",
      "latest": "Succeeded",
      "output": "Release notes check passed.",
      "exitCode": 0
    },
    {
      "id": "qa-digest",
      "name": "Build QA digest",
      "cadence": "Mondays at 08:30",
      "latest": "Paused",
      "output": null,
      "exitCode": null
    }
  ],
  "scenarios": [
    {
      "id": "workspace",
      "label": "Workspace",
      "description": "Mixed sources, saved views and one stale connection."
    },
    {
      "id": "first-run",
      "label": "First run",
      "description": "No connected sources or tasks."
    },
    {
      "id": "last-task",
      "label": "Last task",
      "description": "The remaining writable task in the To do filter.",
      "taskId": "l01"
    }
  ],
  "pageSize": 6,
  "firstRun": {
    "source": {
      "id": "starter-vault",
      "name": "Release Notes",
      "kind": "Obsidian",
      "scope": "Starter Vault / Release",
      "writable": false,
      "lastSync": "Just now",
      "health": "ok"
    },
    "tasks": [
      {
        "id": "starter-checklist",
        "title": "Review the release checklist",
        "status": "todo",
        "source": "starter-vault",
        "reference": "Release/checklist.md",
        "due": null,
        "tags": [
          "review"
        ],
        "body": "Check the release notes and record any missing links."
      },
      {
        "id": "starter-notes",
        "title": "Collect screenshots for the release notes",
        "status": "doing",
        "source": "starter-vault",
        "reference": "Release/screenshots.md",
        "due": null,
        "tags": [],
        "body": "Choose a screenshot for each user-facing change."
      }
    ]
  }
};
