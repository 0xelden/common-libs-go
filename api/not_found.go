package api

import "errors"

// ErrNotFound marks a resource that doesn't exist (or isn't visible to the
// caller). Error and Response answer anything wrapping it with 404 and, outside
// verbose mode, the plain status text: the wrapped message may carry lookup
// details such as SQL filters.
var ErrNotFound = errors.New("not found")
