package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/alswl/apilot/core/pkg/integrations"
)

type detailFieldSlot struct {
	Key     string `json:"key"`
	Visible bool   `json:"visible"`
}

type detailFieldLayout struct {
	Revision uint64            `json:"revision"`
	Slots    []detailFieldSlot `json:"slots"`
}

type detailFieldLayouts struct {
	Version int                          `json:"version"`
	Layouts map[string]detailFieldLayout `json:"layouts"`
}

type detailFieldLayoutStore struct {
	path, problem string
	value         detailFieldLayouts
}

func detailFieldFamily(kind string) string {
	switch kind {
	case "github_repository", "github_issues", managedGitHub:
		return managedGitHub
	default:
		return kind
	}
}

func detailFieldLayoutKey(kind string) string {
	return strconv.Itoa(os.Getuid()) + ":" + detailFieldFamily(kind)
}

func loadDetailFieldLayouts(path string) (detailFieldLayouts, error) {
	store := detailFieldLayouts{Version: 1, Layouts: map[string]detailFieldLayout{}}
	if path == "" {
		return store, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return store, err
	}
	var saved detailFieldLayouts
	if err := json.Unmarshal(data, &saved); err != nil {
		return store, err
	}
	if saved.Version != 1 || saved.Layouts == nil {
		return store, errors.New("unsupported task detail layout format")
	}
	for _, layout := range saved.Layouts {
		seen := make(map[string]bool, len(layout.Slots))
		for _, slot := range layout.Slots {
			if slot.Key == "" || seen[slot.Key] {
				return store, errors.New("invalid task detail field layout")
			}
			seen[slot.Key] = true
		}
	}
	return saved, nil
}

func (s *detailFieldLayoutStore) load(dir string) {
	s.path = filepath.Join(dir, "task-detail-layouts.json")
	saved, err := loadDetailFieldLayouts(s.path)
	if err != nil {
		s.problem = err.Error()
	}
	s.value = saved
}

var errDetailFieldLayoutChanged = errors.New("task detail layout changed")
var errDetailFieldLayoutSync = errors.New("task detail layout directory sync failed")

func (s *detailFieldLayoutStore) save(key string, revision uint64, slots []detailFieldSlot) error {
	if s.path == "" {
		if s.value.Layouts == nil {
			s.value, _ = loadDetailFieldLayouts("")
		}
		if s.value.Layouts[key].Revision != revision {
			return errDetailFieldLayoutChanged
		}
		s.value.Layouts[key] = detailFieldLayout{Revision: revision + 1, Slots: slices.Clone(slots)}
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := integrations.LockFile(s.path + ".lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	saved, err := loadDetailFieldLayouts(s.path)
	if err != nil {
		return err
	}
	if saved.Layouts[key].Revision != revision {
		s.value = saved
		return errDetailFieldLayoutChanged
	}
	if current := saved.Layouts[key]; revision != 0 && slices.Equal(current.Slots, slots) {
		parent, err := os.Open(dir)
		if err != nil {
			return err
		}
		if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
			return errors.Join(errDetailFieldLayoutSync, err)
		}
		s.value, s.problem = saved, ""
		return nil
	}
	saved.Layouts[key] = detailFieldLayout{Revision: revision + 1, Slots: slices.Clone(slots)}
	tmp, err := os.CreateTemp(dir, ".task-detail-layouts-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(saved)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		parent.Close()
		return fmt.Errorf("save task detail layouts: %w", err)
	}
	s.value, s.problem = saved, ""
	if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
		// Rename committed the new revision. Keep memory aligned with the file.
		return errors.Join(errDetailFieldLayoutSync, err)
	}
	return nil
}
