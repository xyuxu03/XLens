package fingerprint

// byteMatcher is a compact Aho-Corasick index over UTF-8 bytes. The former
// general-purpose rune matcher was prohibitively slow to build under the Go
// race detector for the full fingerprint catalog. This implementation keeps
// construction linear in dictionary size and does not change match semantics.
type byteMatcher struct {
	nodes []byteNode
}

type byteNode struct {
	next    map[byte]int
	fail    int
	outputs []int
}

func newByteMatcher(dictionary []string) *byteMatcher {
	m := &byteMatcher{nodes: []byteNode{{next: map[byte]int{}}}}
	for index, word := range dictionary {
		if word == "" {
			continue
		}
		state := 0
		for i := 0; i < len(word); i++ {
			char := word[i]
			next, ok := m.nodes[state].next[char]
			if !ok {
				next = len(m.nodes)
				m.nodes = append(m.nodes, byteNode{next: map[byte]int{}})
				m.nodes[state].next[char] = next
			}
			state = next
		}
		m.nodes[state].outputs = append(m.nodes[state].outputs, index)
	}

	queue := make([]int, 0)
	for _, child := range m.nodes[0].next {
		queue = append(queue, child)
	}
	for head := 0; head < len(queue); head++ {
		state := queue[head]
		for char, child := range m.nodes[state].next {
			failure := m.nodes[state].fail
			for failure != 0 {
				if _, ok := m.nodes[failure].next[char]; !ok {
					failure = m.nodes[failure].fail
					continue
				}
				break
			}
			if fallback, ok := m.nodes[failure].next[char]; ok && fallback != child {
				m.nodes[child].fail = fallback
			}
			m.nodes[child].outputs = append(m.nodes[child].outputs, m.nodes[m.nodes[child].fail].outputs...)
			queue = append(queue, child)
		}
	}
	return m
}

func (m *byteMatcher) Match(text []byte) []int {
	if m == nil || len(m.nodes) == 0 {
		return nil
	}
	state := 0
	var matches []int
	for _, char := range text {
		for state != 0 {
			if _, ok := m.nodes[state].next[char]; ok {
				break
			}
			state = m.nodes[state].fail
		}
		if next, ok := m.nodes[state].next[char]; ok {
			state = next
		}
		matches = append(matches, m.nodes[state].outputs...)
	}
	return matches
}
