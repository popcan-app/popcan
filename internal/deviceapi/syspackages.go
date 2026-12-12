package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

const (
	FeatureSystemPackages = "systemPackages"
	FeatureSignatures     = "signatures"
	FeaturePackageSigners = "packageSigners"
	TargetUser            = "user"
	TargetSystem          = "system"
	MaxSystemPackages     = 64
	maxSignaturePackages  = 500
	maxSystemReply        = 1 << 20
	maxSystemText         = 256
)

var systemStates = []string{"pending-install", "active", "pending-remove"}

func ValidTarget(t string) bool { return t == "" || t == TargetUser || t == TargetSystem }

type SystemPackage struct {
	ID            string `json:"id"`
	Package       string `json:"package"`
	State         string `json:"state" enum:"pending-install,active,pending-remove"`
	VersionCode   int64  `json:"versionCode"`
	VersionName   string `json:"versionName,omitempty"`
	Label         string `json:"label,omitempty"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
	UpdatedOnData bool   `json:"updatedOnData,omitempty"`
	Privileged    bool   `json:"privileged,omitempty"`
}

type SystemPackages struct {
	Packages       []SystemPackage `json:"packages"`
	RebootRequired bool            `json:"rebootRequired"`
	Disabled       bool            `json:"disabled,omitempty"`
}

type SystemRemoval struct {
	Package        string `json:"package"`
	State          string `json:"state" enum:"dropped,pending-remove"`
	RebootRequired bool   `json:"rebootRequired"`
}

type SignaturePackage struct {
	Package   string `json:"package"`
	Requested bool   `json:"requested"`
	Declared  bool   `json:"declared"`
	Granted   bool   `json:"granted"`
	Chosen    bool   `json:"chosen"`
	Installed *bool  `json:"installed,omitempty"`
}

type SignatureState struct {
	Available       bool               `json:"available"`
	Enabled         bool               `json:"enabled"`
	Active          bool               `json:"active"`
	RestartRequired bool               `json:"restartRequired"`
	Packages        []SignaturePackage `json:"packages"`
}

func (s SignatureState) Find(pkg string) (SignaturePackage, bool) {
	i := slices.IndexFunc(s.Packages, func(p SignaturePackage) bool { return p.Package == pkg })
	if i < 0 {
		return SignaturePackage{}, false
	}
	return s.Packages[i], true
}

func (s SystemPackages) Find(pkg string) (SystemPackage, bool) {
	i := slices.IndexFunc(s.Packages, func(p SystemPackage) bool { return p.Package == pkg })
	if i < 0 {
		return SystemPackage{}, false
	}
	return s.Packages[i], true
}

func (c *Client) callRaw(ctx context.Context, method string, params any) ([]byte, error) {
	var out json.RawMessage
	if err := c.Call(ctx, method, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) SystemPackages(ctx context.Context) (SystemPackages, error) {
	b, err := c.callRaw(ctx, "packages.system.list", nil)
	if err != nil {
		return SystemPackages{Packages: []SystemPackage{}}, err
	}
	return DecodeSystemPackages(b)
}

func (c *Client) RemoveSystemPackage(ctx context.Context, pkg string) (SystemRemoval, error) {
	if !ValidPackage(pkg) {
		return SystemRemoval{}, ErrInvalid
	}
	b, err := c.callRaw(ctx, "packages.system.remove", map[string]string{"package": pkg})
	if err != nil {
		return SystemRemoval{}, err
	}
	return DecodeSystemRemoval(b, pkg)
}

func (c *Client) Signatures(ctx context.Context) (SignatureState, error) {
	return c.signatures(ctx, "signatures.state", nil)
}

func (c *Client) SetSignatures(ctx context.Context, enabled bool, pkgs []string) (SignatureState, error) {
	p := map[string]any{"enabled": enabled}
	if enabled {
		if len(pkgs) > maxSignaturePackages {
			return SignatureState{}, ErrInvalid
		}
		for _, pkg := range pkgs {
			if !ValidPackage(pkg) {
				return SignatureState{}, ErrInvalid
			}
		}
		p["packages"] = capSlice(pkgs, maxSignaturePackages)
	}
	return c.signatures(ctx, "signatures.set", p)
}

func (c *Client) GrantSignature(ctx context.Context, pkg string) (SignatureState, error) {
	if !ValidPackage(pkg) {
		return SignatureState{}, ErrInvalid
	}
	return c.signatures(ctx, "signatures.grant", map[string]string{"package": pkg})
}

func (c *Client) RevokeSignature(ctx context.Context, pkg string) (SignatureState, error) {
	if !ValidPackage(pkg) {
		return SignatureState{}, ErrInvalid
	}
	return c.signatures(ctx, "signatures.revoke", map[string]string{"package": pkg})
}

func (c *Client) signatures(ctx context.Context, method string, params any) (SignatureState, error) {
	b, err := c.callRaw(ctx, method, params)
	if err != nil {
		return SignatureState{Packages: []SignaturePackage{}}, err
	}
	return DecodeSignatureState(b)
}

func DecodeSystemPackages(b []byte) (SystemPackages, error) {
	var in SystemPackages
	if len(b) > maxSystemReply || json.Unmarshal(b, &in) != nil {
		return SystemPackages{Packages: []SystemPackage{}}, ErrProtocol
	}
	out := SystemPackages{Packages: []SystemPackage{}, RebootRequired: in.RebootRequired, Disabled: in.Disabled}
	seen := map[string]bool{}
	for _, p := range in.Packages {
		if len(out.Packages) == MaxSystemPackages {
			break
		}
		if !ValidPackage(p.Package) || seen[p.Package] || !slices.Contains(systemStates, p.State) {
			continue
		}
		seen[p.Package] = true
		p.ID = cutString(p.ID, 64)
		p.VersionName = cutString(p.VersionName, maxSystemText)
		p.Label = cutString(p.Label, maxSystemText)
		p.VersionCode = max(p.VersionCode, 0)
		p.Files = max(p.Files, 0)
		p.Bytes = max(p.Bytes, 0)
		out.Packages = append(out.Packages, p)
	}
	slices.SortFunc(out.Packages, func(a, b SystemPackage) int { return strings.Compare(a.Package, b.Package) })
	return out, nil
}

func DecodeSystemRemoval(b []byte, pkg string) (SystemRemoval, error) {
	var r SystemRemoval
	if len(b) > maxSystemReply || json.Unmarshal(b, &r) != nil || r.Package != pkg || (r.State != "dropped" && r.State != "pending-remove") {
		return SystemRemoval{}, ErrProtocol
	}
	return r, nil
}

func DecodeSignatureState(b []byte) (SignatureState, error) {
	var in SignatureState
	if len(b) > maxSystemReply || json.Unmarshal(b, &in) != nil {
		return SignatureState{Packages: []SignaturePackage{}}, ErrProtocol
	}
	out := in
	out.Packages = []SignaturePackage{}
	seen := map[string]bool{}
	for _, p := range in.Packages {
		if len(out.Packages) == maxSignaturePackages {
			break
		}
		if !ValidPackage(p.Package) || seen[p.Package] {
			continue
		}
		seen[p.Package] = true
		out.Packages = append(out.Packages, p)
	}
	slices.SortFunc(out.Packages, func(a, b SignaturePackage) int { return strings.Compare(a.Package, b.Package) })
	return out, nil
}
