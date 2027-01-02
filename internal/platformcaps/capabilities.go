package platformcaps

import "sync"

// ID is a stable, machine-readable capability identifier.
type ID string

const (
	AuthGatewayIdentity       ID = "auth.gateway_identity"
	AuthGatewayExplicitLogin  ID = "auth.gateway_explicit_login"
	AuthGatewayPasswordChange ID = "auth.gateway_password_change"
	AuthGatewayPINReset       ID = "auth.gateway_pin_reset"
	APIStandaloneTCP          ID = "api.standalone_tcp"
	WebPWAInstall             ID = "web.pwa_install"
	DesktopNotifications      ID = "desktop.notifications"
)

// Reason is a stable machine-readable explanation for an unavailable capability.
type Reason string

const (
	ReasonPlatformUnsupported  Reason = "platform.unsupported"
	ReasonTransportUnsupported Reason = "transport.unsupported"
	ReasonRuntimeUnsupported   Reason = "runtime.unsupported"
	ReasonBuildDisabled        Reason = "build.disabled"
	ReasonConfigMissing        Reason = "config.missing"
	ReasonConfigInvalid        Reason = "config.invalid"
	ReasonBindFailed           Reason = "network.bind_failed"
	ReasonRuntimeUnavailable   Reason = "runtime.unavailable"
	ReasonRuntimeStopped       Reason = "runtime.stopped"
	ReasonCapabilityUnknown    Reason = "capability.unknown"
)

// Capability separates platform support, configuration, and current health.
type Capability struct {
	ID        ID     `json:"id"`
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Reason    Reason `json:"reason,omitempty"`
}

// Profile identifies a build and runtime configuration, not an operating system.
type Profile string

const (
	ProfileDefaultDesktop Profile = "default-desktop"
	ProfileDefaultWeb     Profile = "default-web"
	ProfileFnOSGateway    Profile = "fnos-gateway"
	// ProfileFnOSStandaloneWeb is the browser page served by the optional
	// fnOS standalone TCP listener. It has no fnOS gateway identity, so it
	// signs in with OpenMailX accounts like the default web profile, but it
	// ships the fnOS frontend build without a service worker.
	ProfileFnOSStandaloneWeb Profile = "fnos-standalone-web"
)

// RuntimeCondition carries current configuration and health for conditional capabilities.
type RuntimeCondition struct {
	Enabled   bool
	Available bool
	Reason    Reason
}

// Conditions contains entry-point observations that complete the static support matrix.
type Conditions struct {
	StandaloneTCP RuntimeCondition
}

type supportRule struct {
	supported bool
	reason    Reason
}

type definition struct {
	id        ID
	supported map[Profile]supportRule
}

var supportMatrix = []definition{
	{
		id: AuthGatewayIdentity,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonPlatformUnsupported},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: true},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
	{
		id: AuthGatewayExplicitLogin,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonPlatformUnsupported},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: true},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
	{
		id: AuthGatewayPasswordChange,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonPlatformUnsupported},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: true},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
	{
		id: AuthGatewayPINReset,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonPlatformUnsupported},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: true},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
	{
		id: APIStandaloneTCP,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonPlatformUnsupported},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: true},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
	{
		id: WebPWAInstall,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: false, reason: ReasonRuntimeUnsupported},
			ProfileDefaultWeb:        {supported: true},
			ProfileFnOSGateway:       {supported: false, reason: ReasonBuildDisabled},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonBuildDisabled},
		},
	},
	{
		id: DesktopNotifications,
		supported: map[Profile]supportRule{
			ProfileDefaultDesktop:    {supported: true},
			ProfileDefaultWeb:        {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSGateway:       {supported: false, reason: ReasonPlatformUnsupported},
			ProfileFnOSStandaloneWeb: {supported: false, reason: ReasonPlatformUnsupported},
		},
	},
}

// Registry owns the capability facts assembled by one platform entry point.
type Registry struct {
	mu           sync.RWMutex
	order        []ID
	capabilities map[ID]Capability
}

// New resolves the centralized support matrix with current runtime conditions.
func New(profile Profile, conditions Conditions) *Registry {
	registry := &Registry{
		order:        make([]ID, 0, len(supportMatrix)),
		capabilities: make(map[ID]Capability, len(supportMatrix)),
	}
	for _, item := range supportMatrix {
		rule, ok := item.supported[profile]
		if !ok {
			rule = supportRule{reason: ReasonPlatformUnsupported}
		}
		capability := Capability{
			ID:        item.id,
			Supported: rule.supported,
		}
		if rule.supported {
			capability.Enabled = true
			capability.Available = true
		} else {
			capability.Reason = rule.reason
		}
		if item.id == APIStandaloneTCP && rule.supported {
			capability.Enabled = conditions.StandaloneTCP.Enabled
			capability.Available = capability.Enabled && conditions.StandaloneTCP.Available
			if capability.Available {
				capability.Reason = ""
			} else {
				capability.Reason = conditions.StandaloneTCP.Reason
				if capability.Reason == "" {
					capability.Reason = ReasonRuntimeUnavailable
				}
			}
		}
		registry.order = append(registry.order, item.id)
		registry.capabilities[item.id] = capability
	}
	return registry
}

// Get returns one capability when it belongs to the current product contract.
func (r *Registry) Get(id ID) (Capability, bool) {
	if r == nil {
		return Capability{ID: id, Reason: ReasonCapabilityUnknown}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	capability, ok := r.capabilities[id]
	return capability, ok
}

// List returns a stable, independent snapshot suitable for API serialization.
func (r *Registry) List() []Capability {
	if r == nil {
		return []Capability{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Capability, 0, len(r.order))
	for _, id := range r.order {
		result = append(result, r.capabilities[id])
	}
	return result
}

// MarkUnavailable records a runtime health change without changing support or configuration.
func (r *Registry) MarkUnavailable(id ID, reason Reason) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	capability, ok := r.capabilities[id]
	if !ok || !capability.Supported || !capability.Enabled {
		return
	}
	capability.Available = false
	capability.Reason = reason
	if capability.Reason == "" {
		capability.Reason = ReasonRuntimeUnavailable
	}
	r.capabilities[id] = capability
}

// SetStandaloneTCP updates the fnOS entry point's conditional configuration
// and health while leaving its static platform support unchanged.
func (r *Registry) SetStandaloneTCP(condition RuntimeCondition) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	capability, ok := r.capabilities[APIStandaloneTCP]
	if !ok || !capability.Supported {
		return
	}
	capability.Enabled = condition.Enabled
	capability.Available = condition.Enabled && condition.Available
	if capability.Available {
		capability.Reason = ""
	} else {
		capability.Reason = condition.Reason
		if capability.Reason == "" {
			capability.Reason = ReasonRuntimeUnavailable
		}
	}
	r.capabilities[APIStandaloneTCP] = capability
}

// IDs returns the contract identifiers in their stable declaration order.
func IDs() []ID {
	result := make([]ID, 0, len(supportMatrix))
	for _, item := range supportMatrix {
		result = append(result, item.id)
	}
	return result
}
