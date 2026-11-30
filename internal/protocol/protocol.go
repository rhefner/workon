package protocol

import (
	"encoding/json"
	"io"
)

const Version = 1

const (
	ActionCD   = "cd"
	ActionNone = "none"
)

const (
	ExitOK     = 0
	ExitCD     = 10
	ExitCancel = 20
	ExitError  = 1
)

type Response struct {
	Version int    `json:"version"`
	Action  string `json:"action"`
	CWD     string `json:"cwd,omitempty"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

func WriteResponse(w io.Writer, response Response) error {
	encoder := json.NewEncoder(w)
	return encoder.Encode(response)
}

func ExitCodeForResponse(response Response) int {
	if response.Action == ActionCD && response.CWD != "" {
		return ExitCD
	}
	return ExitOK
}
