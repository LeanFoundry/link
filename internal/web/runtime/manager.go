package runtime

import "sync"

type Manager struct {
	local Runtime

	mu            sync.RWMutex
	localOverride Runtime // test-only: forces Current to return a stub
}

func NewManager(localDeps LocalDeps) *Manager {
	return &Manager{local: NewLocal(localDeps)}
}

// SetLocalRuntimeOverride makes Current return rt instead of the real
// local runtime. Test seam for exercising the local dispatch path (sidecars,
// local Xray) without a running child process; pass nil rt to clear.
func (m *Manager) SetLocalRuntimeOverride(rt Runtime) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.localOverride = rt
}

// Current returns the local runtime; remote nodes are not supported.
func (m *Manager) Current() Runtime {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.localOverride != nil {
		return m.localOverride
	}
	return m.local
}

func (m *Manager) Local() Runtime { return m.local }

var (
	managerMu sync.RWMutex
	manager   *Manager
)

func SetManager(m *Manager) {
	managerMu.Lock()
	defer managerMu.Unlock()
	manager = m
}

func GetManager() *Manager {
	managerMu.RLock()
	defer managerMu.RUnlock()
	return manager
}
