package domain

import "errors"

var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	ErrBadOutput     = errors.New("bad agent output")
	ErrNotPublic     = errors.New("address is not public")
	ErrUpwork        = errors.New("upwork is not supported")
	ErrBadURL        = errors.New("not an http or https url")
	ErrBlocked       = errors.New("site blocks automated reading")
)
