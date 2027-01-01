// Copyright IBM Corp. 2019, 2026
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"fmt"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/nomad/plugins/shared/hclspec"
	spec "github.com/opencontainers/runtime-spec/specs-go"

	"github.com/hashicorp/nomad-driver-podman/internal/hclcompat"
)

var (
	// socketBodySpec is the hcl specification for the sockets in the driver object
	socketBodySpec = hclspec.NewObject(map[string]*hclspec.Spec{
		"name":        hclspec.NewAttr("name", "string", false), // If not specified == host_user
		"socket_path": hclspec.NewAttr("socket_path", "string", true),
	})

	// configSpec is the hcl specification returned by the ConfigSchema RPC
	configSpec = hclspec.NewObject(map[string]*hclspec.Spec{
		// image registry authentication options
		"auth": hclspec.NewBlock("auth", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"config": hclspec.NewAttr("config", "string", false),
			"helper": hclspec.NewAttr("helper", "string", false),
		})),

		// volume options
		"volumes": hclspec.NewDefault(hclspec.NewBlock("volumes", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"enabled": hclspec.NewDefault(
				hclspec.NewAttr("enabled", "bool", false),
				hclspec.NewLiteral("true"),
			),
			"selinuxlabel": hclspec.NewAttr("selinuxlabel", "string", false),
		})), hclspec.NewLiteral("{ enabled = true }")),
		// garbage collection options
		// default needed for both if the gc {...} block is not set and
		// if the default fields are missing
		"gc": hclspec.NewDefault(hclspec.NewBlock("gc", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"container": hclspec.NewDefault(
				hclspec.NewAttr("container", "bool", false),
				hclspec.NewLiteral("true"),
			),
		})), hclspec.NewLiteral(`{
			container = true
		}`)),
		// allow TaskRecover to start a still existing, stopped, container during client/driver restart
		"recover_stopped": hclspec.NewDefault(
			hclspec.NewAttr("recover_stopped", "bool", false),
			hclspec.NewLiteral("false"),
		),
		// optional extra_labels to append to all tasks for observability. Globs supported
		"extra_labels": hclspec.NewAttr("extra_labels", "list(string)", false),

		// logging options
		"logging": hclspec.NewDefault(hclspec.NewBlock("logging", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"driver":  hclspec.NewAttr("driver", "string", false),
			"options": hclspec.NewBlockAttrs("options", "string", false),
		})), hclspec.NewLiteral(`{
			driver = "nomad"
			options = {}
		}`)),

		"networking": hclspec.NewDefault(
			hclspec.NewBlock("networking", false,
				hclspec.NewObject(map[string]*hclspec.Spec{
					// empty will default to either pasta (podman 5.0+) or slirp4netns
					"default_rootless_mode": hclspec.NewAttr(
						"default_rootless_mode", "string", false),
				})), hclspec.NewLiteral(`{
			default_rootless_mode = ""
		}`)),

		// A list of sockets for the driver to manage
		"socket": hclspec.NewBlockList("socket", socketBodySpec),
		// the path to the podman api socket
		"socket_path": hclspec.NewAttr("socket_path", "string", false),

		// disable_log_collection indicates whether nomad should collect logs of podman
		// task containers.  If true, logs are not forwarded to nomad.
		"disable_log_collection": hclspec.NewAttr("disable_log_collection", "bool", false),
		"client_http_timeout":    hclspec.NewAttr("client_http_timeout", "string", false),
		"dns_servers":            hclspec.NewAttr("dns_servers", "list(string)", false),
	})

	taskMountBodySpec = hclspec.NewObject(map[string]*hclspec.Spec{
		"type": hclspec.NewDefault(
			hclspec.NewAttr("type", "string", false),
			hclspec.NewLiteral("\"volume\""),
		),
		"target":   hclspec.NewAttr("target", "string", true),
		"source":   hclspec.NewAttr("source", "string", false),
		"readonly": hclspec.NewAttr("readonly", "bool", false),
		"bind_options": hclspec.NewBlock("bind_options", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"propagation": hclspec.NewAttr("propagation", "string", false),
		})),
		"tmpfs_options": hclspec.NewBlock("tmpfs_options", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"size": hclspec.NewAttr("size", "number", false),
			"mode": hclspec.NewAttr("mode", "string", false),
		})),
		"options": hclspec.NewAttr("options", "list(string)", false),
	})

	// taskConfigSpec is the hcl specification for the driver config section of
	// a task within a job. It is returned in the TaskConfigSchema RPC.
	taskConfigSpec = hclspec.NewObject(map[string]*hclspec.Spec{
		"apparmor_profile": hclspec.NewAttr("apparmor_profile", "string", false),
		"args":             hclspec.NewAttr("args", "list(string)", false),
		"auth": hclspec.NewBlock("auth", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"username": hclspec.NewAttr("username", "string", false),
			"password": hclspec.NewAttr("password", "string", false),
			"tls_verify": hclspec.NewDefault(
				hclspec.NewAttr("tls_verify", "bool", false),
				hclspec.NewLiteral("true"),
			),
		})),
		"auth_soft_fail": hclspec.NewAttr("auth_soft_fail", "bool", false),
		"command":        hclspec.NewAttr("command", "string", false),
		"cap_add":        hclspec.NewAttr("cap_add", "list(string)", false),
		"cap_drop":       hclspec.NewAttr("cap_drop", "list(string)", false),
		"selinux_opts":   hclspec.NewAttr("selinux_opts", "list(string)", false),
		"cpu_hard_limit": hclspec.NewAttr("cpu_hard_limit", "bool", false),
		"cpu_cfs_period": hclspec.NewAttr("cpu_cfs_period", "number", false),
		"devices":        hclspec.NewAttr("devices", "list(string)", false),
		"entrypoint":     hclspec.NewAttr("entrypoint", "any", false), // any for compat
		"working_dir":    hclspec.NewAttr("working_dir", "string", false),
		"hostname":       hclspec.NewAttr("hostname", "string", false),
		"image":          hclspec.NewAttr("image", "string", true),
		"arch":           hclspec.NewAttr("arch", "string", false),
		"os":             hclspec.NewAttr("os", "string", false),
		"variant":        hclspec.NewAttr("variant", "string", false),
		"image_pull_timeout": hclspec.NewDefault(
			hclspec.NewAttr("image_pull_timeout", "string", false),
			hclspec.NewLiteral(`"5m"`),
		),
		"init":         hclspec.NewAttr("init", "bool", false),
		"init_path":    hclspec.NewAttr("init_path", "string", false),
		"ipv4_address": hclspec.NewAttr("ipv4_address", "string", false),
		"ipv6_address": hclspec.NewAttr("ipv6_address", "string", false),
		"static_ips":   hclspec.NewAttr("static_ips", "list(string)", false),
		"static_mac":   hclspec.NewAttr("static_mac", "string", false),
		"labels":       hclspec.NewAttr("labels", "list(map(string))", false),
		"logging": hclspec.NewBlock("logging", false, hclspec.NewObject(map[string]*hclspec.Spec{
			"driver":  hclspec.NewAttr("driver", "string", false),
			"options": hclspec.NewAttr("options", "list(map(string))", false),
		})),
		"memory_reservation": hclspec.NewAttr("memory_reservation", "string", false),
		"memory_swap":        hclspec.NewAttr("memory_swap", "string", false),
		"memory_swappiness":  hclspec.NewAttr("memory_swappiness", "number", false),
		"mount":              hclspec.NewBlockList("mount", taskMountBodySpec),
		"network_mode":       hclspec.NewAttr("network_mode", "string", false),
		"ipc_mode":           hclspec.NewAttr("ipc_mode", "string", false),
		"oom_score_adj":      hclspec.NewAttr("oom_score_adj", "number", false),
		"extra_hosts":        hclspec.NewAttr("extra_hosts", "list(string)", false),
		"pids_limit":         hclspec.NewAttr("pids_limit", "number", false),
		"port_map":           hclspec.NewAttr("port_map", "list(map(number))", false),
		"ports":              hclspec.NewAttr("ports", "list(string)", false),
		"privileged":         hclspec.NewAttr("privileged", "bool", false),
		"security_opt":       hclspec.NewAttr("security_opt", "list(string)", false),
		"socket": hclspec.NewDefault(
			hclspec.NewAttr("socket", "string", false),
			hclspec.NewLiteral(`"default"`),
		),
		"sysctl":          hclspec.NewAttr("sysctl", "list(map(string))", false),
		"tmpfs":           hclspec.NewAttr("tmpfs", "list(string)", false),
		"tty":             hclspec.NewAttr("tty", "bool", false),
		"ulimit":          hclspec.NewAttr("ulimit", "list(map(string))", false),
		"volumes":         hclspec.NewAttr("volumes", "list(string)", false),
		"force_pull":      hclspec.NewAttr("force_pull", "bool", false),
		"readonly_rootfs": hclspec.NewAttr("readonly_rootfs", "bool", false),
		"userns":          hclspec.NewAttr("userns", "string", false),
		"shm_size":        hclspec.NewAttr("shm_size", "string", false),
	})
)

// TaskAuthConfig is the tasks authentication configuration
// (there is also auth_soft_fail on the top level)
type TaskAuthConfig struct {
	Username  string `codec:"username"`
	Password  string `codec:"password"`
	TLSVerify bool   `codec:"tls_verify"`
}

// GCConfig is the driver GarbageCollection configuration
type GCConfig struct {
	Container bool `codec:"container"`
}

// LoggingConfig is the driver logging configuration
// keep in sync with `TaskLoggingConfig`
type LoggingConfig struct {
	Driver  string            `codec:"driver"`
	Options map[string]string `codec:"options"`
}

// NetworkingConfig controls default network setup behaviors
type NetworkingConfig struct {
	// DefaultRootlessMode overrides the default network mode when running in
	// rootlessly. By default Podman >5.0 will be defaulted to pasta instead of
	// slirp4netns
	DefaultRootlessMode string `codec:"default_rootless_mode"`
}

// LoggingConfig is the tasks logging configuration
// keep in sync with `LoggingConfig`
type TaskLoggingConfig struct {
	Driver  string              `codec:"driver"`
	Options hclcompat.MapStrStr `codec:"options"`
}

// Empty returns true if the logging configuration is not set.
func (l *TaskLoggingConfig) Empty() bool {
	return l.Driver == "" && len(l.Options) == 0
}

// VolumeConfig is the drivers volume specific configuration
type VolumeConfig struct {
	Enabled      bool   `codec:"enabled"`
	SelinuxLabel string `codec:"selinuxlabel"`
}

type PluginAuthConfig struct {
	FileConfig string `codec:"config"`
	Helper     string `codec:"helper"`
}

type PluginSocketConfig struct {
	Name       string `codec:"name"`
	SocketPath string `codec:"socket_path"`
}

// PluginConfig is the driver configuration set by the SetConfig RPC call
type PluginConfig struct {
	Auth                 PluginAuthConfig     `codec:"auth"`
	Volumes              VolumeConfig         `codec:"volumes"`
	GC                   GCConfig             `codec:"gc"`
	RecoverStopped       bool                 `codec:"recover_stopped"`
	DisableLogCollection bool                 `codec:"disable_log_collection"`
	Socket               []PluginSocketConfig `codec:"socket"`
	SocketPath           string               `codec:"socket_path"`
	ClientHttpTimeout    string               `codec:"client_http_timeout"`
	ExtraLabels          []string             `codec:"extra_labels"`
	DNSServers           []string             `codec:"dns_servers"`
	Logging              LoggingConfig        `codec:"logging"`
	Networking           NetworkingConfig     `codec:"networking"`
}

// LogWarnings will emit logs about known problematic configurations
func (c *PluginConfig) LogWarnings(logger hclog.Logger) {
	if c.RecoverStopped {
		logger.Error("WARNING - use of recover_stopped may cause Nomad agent to not start on system restarts")
	}
}

// TaskConfig is the driver configuration of a task within a job
type TaskConfig struct {
	ApparmorProfile   string              `codec:"apparmor_profile"`
	Args              []string            `codec:"args"`
	Auth              TaskAuthConfig      `codec:"auth"`
	AuthSoftFail      bool                `codec:"auth_soft_fail"`
	Ports             []string            `codec:"ports"`
	Tmpfs             []string            `codec:"tmpfs"`
	Volumes           []string            `codec:"volumes"`
	CapAdd            []string            `codec:"cap_add"`
	CapDrop           []string            `codec:"cap_drop"`
	SelinuxOpts       []string            `codec:"selinux_opts"`
	Command           string              `codec:"command"`
	Devices           []string            `codec:"devices"`
	Entrypoint        any                 `codec:"entrypoint"` // any for compat
	WorkingDir        string              `codec:"working_dir"`
	Hostname          string              `codec:"hostname"`
	Image             string              `codec:"image"`
	ImagePullTimeout  string              `codec:"image_pull_timeout"`
	IPv4Address       string              `codec:"ipv4_address"`
	IPv6Address       string              `codec:"ipv6_address"`
	StaticIPs         []string            `codec:"static_ips"`
	StaticMAC         string              `codec:"static_mac"`
	InitPath          string              `codec:"init_path"`
	Logging           TaskLoggingConfig   `codec:"logging"`
	Labels            hclcompat.MapStrStr `codec:"labels"`
	MemoryReservation string              `codec:"memory_reservation"`
	MemorySwap        string              `codec:"memory_swap"`
	Mounts            []PodmanMount       `codec:"mount"`
	NetworkMode       string              `codec:"network_mode"`
	IPCMode           string              `codec:"ipc_mode"`
	OOMScoreAdj       int16               `codec:"oom_score_adj"`
	ExtraHosts        []string            `codec:"extra_hosts"`
	CPUCFSPeriod      uint64              `codec:"cpu_cfs_period"`
	MemorySwappiness  int64               `codec:"memory_swappiness"`
	PidsLimit         int64               `codec:"pids_limit"`
	PortMap           hclcompat.MapStrInt `codec:"port_map"`
	Socket            string              `codec:"socket"`
	Sysctl            hclcompat.MapStrStr `codec:"sysctl"`
	Ulimit            hclcompat.MapStrStr `codec:"ulimit"`
	CPUHardLimit      bool                `codec:"cpu_hard_limit"`
	Init              bool                `codec:"init"`
	Tty               bool                `codec:"tty"`
	ForcePull         bool                `codec:"force_pull"`
	Arch              string              `codec:"arch"`
	OS                string              `codec:"os"`
	Variant           string              `codec:"variant"`
	Privileged        bool                `codec:"privileged"`
	ReadOnlyRootfs    bool                `codec:"readonly_rootfs"`
	UserNS            string              `codec:"userns"`
	ShmSize           string              `codec:"shm_size"`
	SecurityOpt       []string            `codec:"security_opt"`
}

// PodmanMount represents a mount option.
//
// See https://docs.podman.io/en/stable/markdown/podman-create.1.html#mount-type-type-type-specific-option
//
// Example:
type PodmanMount struct {
	// Type can be one of artifact, bind, devpts, glob, image, ramfs, tmpfs and volume (default)
	Type         string             `codec:"type"`
	Target       string             `codec:"target"`
	Source       string             `codec:"source"`
	Options      []string           `codec:"options"`
	ReadOnly     bool               `codec:"readonly"`
	BindOptions  PodmanBindOptions  `codec:"bind_options"`
	TmpfsOptions PodmanTmpfsOptions `codec:"tmpfs_options"`
}

func (m *PodmanMount) PodmanOptions() []string {
	o := m.Options

	if m.ReadOnly {
		o = append(o, "ro")
	}

	switch m.Type {
	case "bind":
		if m.BindOptions.Propagation != "" {
			o = append(o, m.BindOptions.Propagation)
		}
	case "tmpfs", "ramfs":
		if m.TmpfsOptions.SizeBytes != 0 {
			o = append(o, fmt.Sprintf("size=%d", m.TmpfsOptions.SizeBytes))
		}
		if m.TmpfsOptions.Mode != "" {
			o = append(o, fmt.Sprintf("mode=%s", m.TmpfsOptions.Mode))
		}
	}

	return o
}

func (m *PodmanMount) toPodmanMount() (spec.Mount, error) {
	pm := spec.Mount{
		Type:        m.Type,
		Destination: m.Target,
		Source:      m.Source,
		Options:     m.PodmanOptions(),
	}

	switch m.Type {
	case "tmpfs", "ramfs":
		pm.Source = pm.Type

	}

	return pm, nil
}

type PodmanBindOptions struct {
	Propagation string `codec:"propagation"`
}

type PodmanTmpfsOptions struct {
	SizeBytes int64  `codec:"size"`
	Mode      string `codec:"mode"`
}
