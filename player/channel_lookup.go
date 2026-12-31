package player

import "strings"

// FindChannel 按 key / tvg-id / 频道名 / tvg-name 查找频道（先精确，后归一化名），
// 供台标和节目单接口共用。找不到时返回 nil。
func (m *Manager) FindChannel(q string) *Channel {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if c := m.channels[q]; c != nil {
		return c
	}
	for _, c := range m.order {
		if c.Key == q || c.TVGID == q || c.Name == q || c.TVGName == q {
			return c
		}
	}
	nq := normalizeChannelName(q)
	if nq == "" {
		return nil
	}
	for _, c := range m.order {
		if normalizeChannelName(c.Name) == nq || normalizeChannelName(c.TVGName) == nq ||
			(c.TVGID != "" && normalizeChannelName(c.TVGID) == nq) {
			return c
		}
	}
	return nil
}
