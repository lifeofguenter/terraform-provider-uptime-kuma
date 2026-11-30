package kuma

import (
	"encoding/json"
	"strconv"
	"sync"
)

// Several objects have no event that reads one of them: the server pushes the
// whole list at login and again after every change, to every connection of
// the user. state keeps the latest of each list. The reader goroutine applies
// an event before it delivers the answer to any call the server answered
// after sending it, so a call that changed a list sees the new one.
type state struct {
	mu           sync.RWMutex
	monitors     map[int64]json.RawMessage
	maintenances map[int64]json.RawMessage
	lists        map[string][]json.RawMessage
	info         Info
	setup        bool
}

// The events whose only argument is a whole list.
var listEvents = map[string]bool{
	"notificationList":  true,
	"proxyList":         true,
	"dockerHostList":    true,
	"apiKeyList":        true,
	"remoteBrowserList": true,
}

func newState() *state {
	return &state{
		monitors:     map[int64]json.RawMessage{},
		maintenances: map[int64]json.RawMessage{},
		lists:        map[string][]json.RawMessage{},
	}
}

func (s *state) apply(event string, args []json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case event == "setup":
		s.setup = true
	case len(args) == 0:
	case event == "info":
		var info Info
		if json.Unmarshal(args[0], &info) == nil {
			if info.Version == "" {
				info.Version = s.info.Version
			}

			s.info = info
		}
	case event == "monitorList":
		s.monitors = decodeByID(args[0])
	case event == "updateMonitorIntoList":
		for id, m := range decodeByID(args[0]) {
			s.monitors[id] = m
		}
	case event == "deleteMonitorFromList":
		var id int64
		if json.Unmarshal(args[0], &id) == nil {
			delete(s.monitors, id)
		}
	case event == "maintenanceList":
		s.maintenances = decodeByID(args[0])
	case listEvents[event]:
		var list []json.RawMessage
		if json.Unmarshal(args[0], &list) == nil {
			s.lists[event] = list
		}
	}
}

// decodeByID reads an object keyed by id, the shape of the monitor and
// maintenance lists.
func decodeByID(raw json.RawMessage) map[int64]json.RawMessage {
	var byKey map[string]json.RawMessage
	if json.Unmarshal(raw, &byKey) != nil {
		return map[int64]json.RawMessage{}
	}

	out := make(map[int64]json.RawMessage, len(byKey))

	for k, v := range byKey {
		id, err := strconv.ParseInt(k, 10, 64)
		if err == nil {
			out[id] = v
		}
	}

	return out
}

func (s *state) list(event string) []json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.lists[event]
}

// removeFromList drops an object from a list the server only sends again
// after it has answered the delete.
func (s *state) removeFromList(event string, id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var kept []json.RawMessage

	for _, raw := range s.lists[event] {
		var obj struct {
			ID int64 `json:"id"`
		}

		if json.Unmarshal(raw, &obj) == nil && obj.ID == id {
			continue
		}

		kept = append(kept, raw)
	}

	s.lists[event] = kept
}

func (s *state) monitor(id int64) (json.RawMessage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	m, ok := s.monitors[id]

	return m, ok
}

func (s *state) allMonitors() []json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]json.RawMessage, 0, len(s.monitors))
	for _, m := range s.monitors {
		out = append(out, m)
	}

	return out
}

func (s *state) removeMonitor(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.monitors, id)
}

func (s *state) maintenance(id int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, ok := s.maintenances[id]

	return ok
}

func (s *state) removeMaintenance(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.maintenances, id)
}

func (s *state) getInfo() Info {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.info
}

func (s *state) needsSetup() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.setup
}

func (s *state) resetSetup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.setup = false
}
