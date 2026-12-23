package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/firewalladmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type firewallService interface {
	Firewall(context.Context) (firewalladmin.Snapshot, error)
	ApplyFirewallPolicy(context.Context, firewalladmin.PolicyRequest) (firewalladmin.Snapshot, error)
	ConfirmFirewall(context.Context) (firewalladmin.Snapshot, error)
	RollbackFirewall(context.Context) (firewalladmin.Snapshot, error)
	SyncFirewall(context.Context) (firewalladmin.Snapshot, error)
	AddFirewallRule(context.Context, firewalladmin.RuleRequest) (firewalladmin.Snapshot, error)
	ToggleFirewallRule(context.Context, firewalladmin.ToggleRuleRequest) (firewalladmin.Snapshot, error)
	DeleteFirewallRule(context.Context, string) (firewalladmin.Snapshot, error)
	MoveFirewallRule(context.Context, firewalladmin.MoveRuleRequest) (firewalladmin.Snapshot, error)
	SetFirewallAutoBlock(context.Context, firewalladmin.AutoBlockPolicy) (firewalladmin.Snapshot, error)
	AddFirewallBlockIP(context.Context, firewalladmin.BlockIPRequest) (firewalladmin.Snapshot, error)
	RemoveFirewallBlockIP(context.Context, firewalladmin.UnblockIPRequest) (firewalladmin.Snapshot, error)
	RecordFirewallAuthFailure(context.Context, string) error
}

func registerFirewall(mux *http.ServeMux, service firewallService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			firewalladmin.Reply(w, 0, nil, storage.Failed("firewall_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/security/firewall", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.Firewall(r.Context())
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/policy", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.PolicyRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			firewalladmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.ApplyFirewallPolicy(r.Context(), req)
		firewalladmin.Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.ConfirmFirewall(r.Context())
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.RollbackFirewall(r.Context())
		firewalladmin.Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/sync", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.SyncFirewall(r.Context())
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/rules", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.RuleRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized("validate"); err != nil {
			firewalladmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.AddFirewallRule(r.Context(), req)
		firewalladmin.Reply(w, http.StatusCreated, snap, err)
	})
	mux.HandleFunc("PUT /api/security/firewall/rules/toggle", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.ToggleRuleRequest
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.ToggleFirewallRule(r.Context(), req)
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("DELETE /api/security/firewall/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.DeleteFirewallRule(r.Context(), r.PathValue("id"))
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/rules/move", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.MoveRuleRequest
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.MoveFirewallRule(r.Context(), req)
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /api/security/firewall/autoblock", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.AutoBlockPolicy
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			firewalladmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.SetFirewallAutoBlock(r.Context(), req)
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/blocks", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.BlockIPRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.AddFirewallBlockIP(r.Context(), req)
		firewalladmin.Reply(w, http.StatusCreated, snap, err)
	})
	mux.HandleFunc("POST /api/security/firewall/blocks/remove", func(w http.ResponseWriter, r *http.Request) {
		var req firewalladmin.UnblockIPRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.RemoveFirewallBlockIP(r.Context(), req)
		firewalladmin.Reply(w, http.StatusOK, snap, err)
	})
}
