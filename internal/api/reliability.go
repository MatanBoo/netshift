package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// RegisterReliability wires safe-apply and support-bundle endpoints onto mux.
func RegisterReliability(mux *http.ServeMux, ctrl Controller, prefixes ...string) {
	rel, ok := ctrl.(ReliabilityController)
	if !ok {
		return
	}
	if len(prefixes) == 0 {
		prefixes = []string{""}
	}
	for _, prefix := range prefixes {
		p := prefix
		mux.HandleFunc(p+"/v1/config", func(w http.ResponseWriter, r *http.Request) {
			handleConfigDocument(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/config/validate", func(w http.ResponseWriter, r *http.Request) {
			handleConfigValidate(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/config/apply", func(w http.ResponseWriter, r *http.Request) {
			handleConfigApply(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/config/confirm", func(w http.ResponseWriter, r *http.Request) {
			handleConfigConfirm(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/config/rollback", func(w http.ResponseWriter, r *http.Request) {
			handleConfigRollback(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/config/status", func(w http.ResponseWriter, r *http.Request) {
			handleConfigStatus(w, r, rel)
		})
		mux.HandleFunc(p+"/v1/support-bundle", func(w http.ResponseWriter, r *http.Request) {
			handleSupportBundle(w, r, rel)
		})
	}
}

func handleConfigDocument(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	doc, err := rel.ConfigDocument()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func handleConfigValidate(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	yamlText, err := readYAMLBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := rel.ValidateConfigYAML(yamlText); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func handleConfigApply(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req ConfigApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	st, err := rel.ApplyConfig(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func handleConfigConfirm(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := rel.ConfirmConfig()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func handleConfigRollback(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := rel.RollbackConfig()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func handleConfigStatus(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, rel.ConfigApplyStatus())
}

func handleSupportBundle(w http.ResponseWriter, r *http.Request, rel ReliabilityController) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name, payload, err := rel.SupportBundle()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if name == "" {
		name = "netshift-support.tar.gz"
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func readYAMLBody(r *http.Request) (string, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var req struct {
		YAML string `json:"yaml"`
	}
	if json.Unmarshal(data, &req) == nil && strings.TrimSpace(req.YAML) != "" {
		return req.YAML, nil
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return "", errYAMLRequired
	}
	return string(data), nil
}

var errYAMLRequired = yamlRequiredError{}

type yamlRequiredError struct{}

func (yamlRequiredError) Error() string { return "yaml is required" }
