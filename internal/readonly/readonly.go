// Package readonly marks the requests of visitors who may look at everything and store nothing: those of
// the public demo, where all of them share one account.
package readonly

import (
	"context"
	"errors"
)

// Err is what storing something ends with. Its text is for the user.
var Err = errors.New("In der Demo nicht möglich.")

type key struct{}

// Mark returns a context whose work must not change anything.
func Mark(ctx context.Context) context.Context { return context.WithValue(ctx, key{}, true) }

// On says whether ctx belongs to such a visitor.
func On(ctx context.Context) bool { return ctx.Value(key{}) != nil }
