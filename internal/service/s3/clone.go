package s3

import (
	"encoding/json"
	"maps"
	"slices"
)

// What MemoryStorage returns is a copy: the stored values change under its
// lock, which the caller of a getter does not hold. Bodies are shared, as they
// are replaced and never modified.

// clone returns a copy of the object.
func (o *Object) clone() *Object {
	c := *o
	c.Metadata = maps.Clone(o.Metadata)
	c.Tags = maps.Clone(o.Tags)

	if o.ACL != nil {
		c.ACL = o.ACL.clone()
	}

	if o.Restore != nil {
		restore := *o.Restore
		c.Restore = &restore
	}

	return &c
}

// clone returns a copy of the ACL.
func (a *ObjectACL) clone() *ObjectACL {
	c := *a
	c.Grants = slices.Clone(a.Grants)

	return &c
}

// clone returns a copy of the upload and of its parts.
func (u *MultipartUpload) clone() *MultipartUpload {
	c := *u
	c.Metadata = maps.Clone(u.Metadata)
	c.Parts = make(map[int]*Part, len(u.Parts))

	for number, part := range u.Parts {
		c.Parts[number] = part.clone()
	}

	return &c
}

// clone returns a copy of the part.
func (p *Part) clone() *Part {
	c := *p

	return &c
}

// deepCopy returns a copy of a configuration that shares nothing with it. It
// goes through JSON, as a snapshot does, so no field can be left out.
func deepCopy[T any](v T) T {
	var c T

	data, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(data, &c)
	}

	if err != nil {
		// Unreachable for a value that a snapshot can hold.
		return v
	}

	return c
}
