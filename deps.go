//go:build tools

package main

import (
	_ "google.golang.org/adk/v2/agent"
	_ "google.golang.org/adk/v2/agent/llmagent"
	_ "google.golang.org/adk/v2/model"
	_ "google.golang.org/adk/v2/model/gemini"
	_ "google.golang.org/adk/v2/runner"
	_ "google.golang.org/adk/v2/session"
	_ "google.golang.org/adk/v2/tool"
	_ "google.golang.org/adk/v2/tool/functiontool"
	_ "google.golang.org/genai"
)
