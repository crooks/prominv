// Package children models Ansible inventory child groups and their member hosts.
package children

import (
	"errors"
	"sort"
)

// allGroup is the special group that holds every host. It must never be listed
// as a child of itself.
const allGroup = "all"

var (
	ErrChildNotFound = errors.New("child not found")
	ErrChildExists   = errors.New("child already exists")
)

// Children maps a group name to its Child.
type Children map[string]Child

// Child is a named group and its set of member hosts.
type Child struct {
	Name    string
	Members map[string]struct{}
}

// NewChildren returns an empty Children collection.
func NewChildren() Children {
	return make(Children)
}

func newChild(name string) Child {
	return Child{Name: name, Members: make(map[string]struct{})}
}

// AddChild creates an empty group. It returns ErrChildExists if the group is already present.
func (c Children) AddChild(name string) error {
	if _, ok := c[name]; ok {
		return ErrChildExists
	}
	c[name] = newChild(name)
	return nil
}

// DelChild deletes a group. If the group does not exist, nothing is done.
func (c Children) DelChild(name string) {
	delete(c, name)
}

// GetChild returns the named group, or ErrChildNotFound.
func (c Children) GetChild(name string) (Child, error) {
	child, ok := c[name]
	if !ok {
		return Child{}, ErrChildNotFound
	}
	return child, nil
}

// GetAllChildren returns the sorted names of all groups.
// The "all" group is excluded when includeAll is false.
func (c Children) GetAllChildren(includeAll bool) []string {
	names := make([]string, 0, len(c))
	for name := range c {
		if !includeAll && name == allGroup {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MemberSlice returns the sorted members of the named group, or ErrChildNotFound.
func (c Children) MemberSlice(name string) ([]string, error) {
	child, ok := c[name]
	if !ok {
		return nil, ErrChildNotFound
	}
	members := make([]string, 0, len(child.Members))
	for host := range child.Members {
		members = append(members, host)
	}
	sort.Strings(members)
	return members, nil
}

// AddMember adds a host to the named group, creating the group if necessary.
func (c Children) AddMember(name, host string) {
	child, ok := c[name]
	if !ok {
		child = newChild(name)
		c[name] = child
	}
	child.Members[host] = struct{}{}
}
