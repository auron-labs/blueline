package ble

// ids.go: fresh names for layers and comments that collide with nothing in
// the document.

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// uniqueNames hands out names that are not in use and never the same one
// twice, so a batch of layers can be named before any is added.
type uniqueNames struct {
	used map[string]bool
	// next resumes each series where its last search stopped; probing from
	// the start on every call makes naming N layers quadratic.
	next map[string]int
}

func newUniqueNames(used map[string]bool) *uniqueNames {
	return &uniqueNames{used: used, next: map[string]int{}}
}

// take returns the first of name(start), name(start+1), ... that is not in
// use, and marks it used. Names of one series share a counter.
func (u *uniqueNames) take(series string, start int, name func(int) string) string {
	for i := max(u.next[series], start); ; i++ {
		if id := name(i); !u.used[id] {
			u.used[id] = true
			u.next[series] = i + 1
			return id
		}
	}
}

// takeSuffixed returns first, or when that is in use the first free
// prefix+n with n counting up from start.
func (u *uniqueNames) takeSuffixed(first, prefix string, start int) string {
	return u.take(first, start-1, func(i int) string {
		if i == start-1 {
			return first
		}
		return prefix + strconv.Itoa(i)
	})
}

// nodeID is the id given to the n-th layer of a type: "<type>-<n>".
func nodeID(prefix string, n int) string { return prefix + "-" + strconv.Itoa(n) }

// generatedID matches the ids nodeID makes for the format's node types.
var generatedID = regexp.MustCompile(`^(` + strings.Join(slices.Sorted(maps.Keys(nodeTypes)), "|") + `)-\d+$`)

func (d *Document) usedIDs() map[string]bool {
	used := map[string]bool{}
	d.EachNode(func(n *Node) bool { used[n.ID] = true; return true })
	return used
}

// NewID returns a fresh "<prefix>-<n>" id that is unused in the document.
func (d *Document) NewID(prefix string) string { return d.IDAllocator()(prefix) }

// IDAllocator returns a generator of ids that are unused in the document and
// never repeat, so a batch of nodes can be built before any is added.
// NewID alone repeats an id until its node is in the tree.
func (d *Document) IDAllocator() func(prefix string) string {
	names := newUniqueNames(d.usedIDs())
	return func(prefix string) string {
		if prefix == "" {
			prefix = "node"
		}
		return names.take(prefix, 1, func(i int) string { return nodeID(prefix, i) })
	}
}

// commentID is the id given to the n-th comment: "c<n>".
func commentID(n int) string { return "c" + strconv.Itoa(n) }

func usedCommentIDs(comments []Comment) map[string]bool {
	used := make(map[string]bool, len(comments))
	for _, c := range comments {
		used[c.ID] = true
	}
	return used
}
