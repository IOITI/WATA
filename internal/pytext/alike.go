package pytext

import (
	"cmp"
	"fmt"
	"slices"
)

// What follows is difflib's: what two sequences have in common, the longest stretch first, then the same on each side of
// it. It says which name a mistyped one looks like, and what changed between two versions of a text.

// stretch is what two sequences have in common: a[a:a+size] is b[b:b+size].
type stretch struct{ a, b, size int }

type comparison[E comparable] struct {
	a, b   []E
	places map[E][]int // where each element of b is
}

func compare[E comparable](a, b []E) *comparison[E] {
	c := &comparison[E]{a, b, make(map[E][]int, len(b))}
	for i, one := range b {
		c.places[one] = append(c.places[one], i)
	}
	// In a long sequence, what is everywhere (an empty line) says nothing of where the two match.
	if long := 200; len(b) >= long {
		for one, places := range c.places {
			if len(places) > len(b)/100+1 {
				delete(c.places, one)
			}
		}
	}
	return c
}

// longest is the longest stretch of a[fromA:toA] and b[fromB:toB], the first one in a, then in b.
func (c *comparison[E]) longest(fromA, toA, fromB, toB int) stretch {
	best := stretch{fromA, fromB, 0}
	ending := map[int]int{} // how long the stretch that ends at each place of b is, at the element of a before
	for i := fromA; i < toA; i++ {
		now := map[int]int{}
		for _, j := range c.places[c.a[i]] {
			if j < fromB {
				continue
			}
			if j >= toB {
				break
			}
			size := ending[j-1] + 1
			now[j] = size
			if size > best.size {
				best = stretch{i - size + 1, j - size + 1, size}
			}
		}
		ending = now
	}
	// What is everywhere belongs to it still, when it stands beside.
	for best.a > fromA && best.b > fromB && c.a[best.a-1] == c.b[best.b-1] {
		best = stretch{best.a - 1, best.b - 1, best.size + 1}
	}
	for best.a+best.size < toA && best.b+best.size < toB && c.a[best.a+best.size] == c.b[best.b+best.size] {
		best.size++
	}
	return best
}

// common are the stretches in the order of the sequences, none beside another in both. The last one, of nothing, is at
// their ends.
func (c *comparison[E]) common() []stretch {
	type part struct{ fromA, toA, fromB, toB int }
	var found []stretch
	for left := []part{{0, len(c.a), 0, len(c.b)}}; len(left) > 0; {
		p := left[len(left)-1]
		left = left[:len(left)-1]
		one := c.longest(p.fromA, p.toA, p.fromB, p.toB)
		if one.size == 0 {
			continue
		}
		found = append(found, one)
		left = append(left, part{p.fromA, one.a, p.fromB, one.b}, part{one.a + one.size, p.toA, one.b + one.size, p.toB})
	}
	slices.SortFunc(found, func(x, y stretch) int { return cmp.Compare(x.a, y.a) })
	var joined []stretch
	for _, one := range found {
		if n := len(joined); n > 0 && joined[n-1].a+joined[n-1].size == one.a && joined[n-1].b+joined[n-1].size == one.b {
			joined[n-1].size += one.size
			continue
		}
		joined = append(joined, one)
	}
	return append(joined, stretch{len(c.a), len(c.b), 0})
}

// Alike is how much two texts are, from 0 to 1.
func Alike(a, b string) float64 {
	c, same := compare([]rune(a), []rune(b)), 0
	if len(c.a)+len(c.b) == 0 {
		return 1
	}
	for _, one := range c.common() {
		same += one.size
	}
	return 2 * float64(same) / float64(len(c.a)+len(c.b))
}

// Closest is the name that a text looks like most, "" when none is at least so much alike.
func Closest(text string, names []string, least float64) string {
	best, closest := least, ""
	for _, name := range names {
		if alike := Alike(name, text); alike > best || alike == best && name > closest {
			best, closest = alike, name
		}
	}
	return closest
}

// Diff is what changed between two versions of some lines, as a unified diff with so many lines around each change. It is
// empty when nothing did.
func Diff(before, after []string, from, to string, around int) []string {
	var lines []string
	for _, group := range compare(before, after).changes(around) {
		if lines == nil {
			lines = []string{"--- " + from, "+++ " + to}
		}
		first, last := group[0], group[len(group)-1]
		lines = append(lines, fmt.Sprintf("@@ -%s +%s @@", lineRange(first.fromA, last.toA), lineRange(first.fromB, last.toB)))
		for _, one := range group {
			if one.same {
				for _, line := range before[one.fromA:one.toA] {
					lines = append(lines, " "+line)
				}
				continue
			}
			for _, line := range before[one.fromA:one.toA] {
				lines = append(lines, "-"+line)
			}
			for _, line := range after[one.fromB:one.toB] {
				lines = append(lines, "+"+line)
			}
		}
	}
	return lines
}

// lineRange names lines as a unified diff does: the first one, and how many there are.
func lineRange(from, to int) string {
	switch to - from {
	case 1:
		return fmt.Sprint(from + 1)
	case 0:
		return fmt.Sprintf("%d,0", from)
	}
	return fmt.Sprintf("%d,%d", from+1, to-from)
}

// change turns a[fromA:toA] into b[fromB:toB], which are the same when nothing changed there.
type change struct {
	same                   bool
	fromA, toA, fromB, toB int
}

// changes are those from a to b, each with so many elements around it. Those that share some are in one group.
func (c *comparison[E]) changes(around int) [][]change {
	var all []change
	a, b := 0, 0
	for _, one := range c.common() {
		if a < one.a || b < one.b {
			all = append(all, change{false, a, one.a, b, one.b})
		}
		a, b = one.a+one.size, one.b+one.size
		if one.size > 0 {
			all = append(all, change{true, one.a, a, one.b, b})
		}
	}
	// What is the same is cut to what stands around the changes on each of its sides.
	if last := len(all) - 1; last >= 0 {
		if one := &all[0]; one.same {
			one.fromA, one.fromB = max(one.fromA, one.toA-around), max(one.fromB, one.toB-around)
		}
		if one := &all[last]; one.same {
			one.toA, one.toB = min(one.toA, one.fromA+around), min(one.toB, one.fromB+around)
		}
	}
	var groups [][]change
	var group []change
	for _, one := range all {
		if one.same && one.toA-one.fromA > 2*around {
			groups = append(groups, append(group, change{true, one.fromA, one.fromA + around, one.fromB, one.fromB + around}))
			group = nil
			one.fromA, one.fromB = one.toA-around, one.toB-around
		}
		group = append(group, one)
	}
	if len(group) > 1 || len(group) == 1 && !group[0].same {
		groups = append(groups, group)
	}
	return groups
}
