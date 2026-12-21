//go:build fnos

package fnos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"github.com/openmailx/openmailx/internal/platformcaps"
)

var (
	errInvalidStandaloneTCPConfig = errors.New("invalid standalone TCP configuration")
	errStandaloneTCPBind          = errors.New("standalone TCP bind failed")
	errStandaloneTCPPersist       = errors.New("standalone TCP configuration could not be saved")
	errStandaloneTCPClosed        = errors.New("standalone TCP controller is closed")
)

type standaloneTCPStatus struct {
	Supported   bool                `json:"supported"`
	Enabled     bool                `json:"enabled"`
	Available   bool                `json:"available"`
	Reason      platformcaps.Reason `json:"reason,omitempty"`
	BindAddress string              `json:"bindAddress"`
	ServicePort int                 `json:"servicePort"`
}

type standaloneTCPRuntime struct {
	config   networkConfig
	listener net.Listener
	server   *http.Server
}

// standaloneTCPController owns both the persisted preference and the optional
// TCP listener. A new listener is opened and persisted before it replaces an
// older runtime, so failed updates never partially disable a working endpoint.
type standaloneTCPController struct {
	mu           sync.Mutex
	path         string
	api          http.Handler
	mcp          http.Handler
	capabilities *platformcaps.Registry
	logger       *slog.Logger
	listen       func(network, address string) (net.Listener, error)

	config     networkConfig
	configured bool
	condition  platformcaps.RuntimeCondition
	current    *standaloneTCPRuntime
	closed     bool
}

func newStandaloneTCPController(
	path string,
	api http.Handler,
	mcp http.Handler,
	capabilities *platformcaps.Registry,
	logger *slog.Logger,
) *standaloneTCPController {
	return &standaloneTCPController{
		path:         path,
		api:          api,
		mcp:          mcp,
		capabilities: capabilities,
		logger:       logger,
		listen:       net.Listen,
		condition: platformcaps.RuntimeCondition{
			Reason: platformcaps.ReasonConfigMissing,
		},
	}
}

func (c *standaloneTCPController) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()

	config, enabled, err := LoadNetworkConfig(c.path)
	if err != nil {
		c.logger.Warn("standalone API disabled: invalid network configuration", "path", c.path, "error", err)
		c.setConditionLocked(platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigInvalid})
		return
	}
	if !enabled {
		c.setConditionLocked(platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing})
		return
	}
	c.config = config
	c.configured = true
	c.startConfiguredLocked(config)
}

func (c *standaloneTCPController) Status() standaloneTCPStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	capability, _ := c.capabilities.Get(platformcaps.APIStandaloneTCP)
	status := standaloneTCPStatus{
		Supported: capability.Supported,
		Enabled:   c.condition.Enabled,
		Available: c.condition.Available,
		Reason:    c.condition.Reason,
	}
	if c.configured {
		status.BindAddress = c.config.BindAddress
		status.ServicePort = c.config.ServicePort
	}
	return status
}

func (c *standaloneTCPController) Configure(bindAddress string, servicePort int) (standaloneTCPStatus, error) {
	config, enabled, err := validateNetworkConfig(networkConfig{
		BindAddress: bindAddress,
		ServicePort: servicePort,
	})
	if err != nil {
		return standaloneTCPStatus{}, fmt.Errorf("%w: %v", errInvalidStandaloneTCPConfig, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return standaloneTCPStatus{}, errStandaloneTCPClosed
	}
	if !enabled {
		if err := writeNetworkConfig(c.path, networkConfig{}); err != nil {
			c.logger.Error("standalone API configuration was not disabled", "path", c.path, "error", err)
			return standaloneTCPStatus{}, fmt.Errorf("%w: %v", errStandaloneTCPPersist, err)
		}
		c.config = networkConfig{}
		c.configured = false
		c.stopCurrentLocked()
		c.setConditionLocked(platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing})
		c.logger.Info("standalone REST API and MCP disabled")
		return c.statusLocked(), nil
	}
	if c.current != nil && c.configured && c.config == config &&
		c.current.config == config && c.condition.Available {
		return c.statusLocked(), nil
	}

	listener, err := c.listen("tcp", config.ListenAddress())
	if err != nil {
		c.logger.Warn("standalone API configuration was not applied: TCP listener could not bind", "address", config.ListenAddress(), "error", err)
		return standaloneTCPStatus{}, fmt.Errorf("%w: %v", errStandaloneTCPBind, err)
	}
	if err := writeNetworkConfig(c.path, config); err != nil {
		_ = listener.Close()
		c.logger.Error("standalone API configuration was not changed", "path", c.path, "error", err)
		return standaloneTCPStatus{}, fmt.Errorf("%w: %v", errStandaloneTCPPersist, err)
	}

	previous := c.current
	runtime := &standaloneTCPRuntime{
		config:   config,
		listener: listener,
		server:   newHTTPServer(standaloneTCPHandler(c.api, c.mcp)),
	}
	c.config = config
	c.configured = true
	c.current = runtime
	c.setConditionLocked(platformcaps.RuntimeCondition{Enabled: true, Available: true})
	go c.serve(runtime)
	if previous != nil {
		_ = previous.server.Close()
	}
	if ip := net.ParseIP(config.BindAddress); ip != nil && ip.IsUnspecified() {
		c.logger.Warn("standalone API is reachable from every network interface; restrict bind_address when possible", "address", listener.Addr().String())
	}
	c.logger.Info("standalone REST API and MCP enabled on explicit TCP listener", "address", listener.Addr().String())
	return c.statusLocked(), nil
}

func (c *standaloneTCPController) startConfiguredLocked(config networkConfig) {
	listener, err := c.listen("tcp", config.ListenAddress())
	if err != nil {
		c.setConditionLocked(platformcaps.RuntimeCondition{
			Enabled: true,
			Reason:  platformcaps.ReasonBindFailed,
		})
		c.logger.Warn("standalone API disabled: TCP listener could not bind", "address", config.ListenAddress(), "error", err)
		return
	}
	runtime := &standaloneTCPRuntime{
		config:   config,
		listener: listener,
		server:   newHTTPServer(standaloneTCPHandler(c.api, c.mcp)),
	}
	c.current = runtime
	c.setConditionLocked(platformcaps.RuntimeCondition{Enabled: true, Available: true})
	go c.serve(runtime)
	if ip := net.ParseIP(config.BindAddress); ip != nil && ip.IsUnspecified() {
		c.logger.Warn("standalone API is reachable from every network interface; restrict bind_address when possible", "address", listener.Addr().String())
	}
	c.logger.Info("standalone REST API and MCP enabled on explicit TCP listener", "address", listener.Addr().String())
}

func (c *standaloneTCPController) serve(runtime *standaloneTCPRuntime) {
	err := runtime.server.Serve(runtime.listener)
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.current != runtime {
		return
	}
	c.current = nil
	c.setConditionLocked(platformcaps.RuntimeCondition{
		Enabled: true,
		Reason:  platformcaps.ReasonRuntimeStopped,
	})
	c.logger.Error("optional standalone API listener stopped; unified gateway remains available", "error", err)
}

func (c *standaloneTCPController) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	current := c.current
	c.current = nil
	if c.condition.Enabled {
		c.setConditionLocked(platformcaps.RuntimeCondition{
			Enabled: true,
			Reason:  platformcaps.ReasonRuntimeStopped,
		})
	}
	c.mu.Unlock()
	if current == nil {
		return nil
	}
	return current.server.Shutdown(ctx)
}

func (c *standaloneTCPController) stopCurrentLocked() {
	current := c.current
	c.current = nil
	if current == nil {
		return
	}
	_ = current.server.Close()
	_ = current.listener.Close()
}

func (c *standaloneTCPController) setConditionLocked(condition platformcaps.RuntimeCondition) {
	if condition.Available {
		condition.Enabled = true
		condition.Reason = ""
	} else if condition.Reason == "" {
		condition.Reason = platformcaps.ReasonRuntimeUnavailable
	}
	c.condition = condition
	c.capabilities.SetStandaloneTCP(condition)
}

func (c *standaloneTCPController) statusLocked() standaloneTCPStatus {
	capability, _ := c.capabilities.Get(platformcaps.APIStandaloneTCP)
	status := standaloneTCPStatus{
		Supported: capability.Supported,
		Enabled:   c.condition.Enabled,
		Available: c.condition.Available,
		Reason:    c.condition.Reason,
	}
	if c.configured {
		status.BindAddress = c.config.BindAddress
		status.ServicePort = c.config.ServicePort
	}
	return status
}
