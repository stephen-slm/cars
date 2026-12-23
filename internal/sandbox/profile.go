package sandbox

import (
	"fmt"
	"time"

	"github.com/moby/moby/api/types/system"

	"compile-and-run-sandbox/internal/config"
	"compile-and-run-sandbox/internal/memory"
)

type Runtime string

const (
	Default Runtime = ""
	GVisor  Runtime = "runsc"
)

func (r Runtime) String() string {
	return string(r)
}

type Profile struct {
	// The runtime the container image will be used. Please reference Runtime
	// for more information about which runtimes are currently supported.
	Runtime Runtime
	// If the container should be automatically removed at the end of execution.
	AutoRemove bool
	// The max amount of timeout for the given executed code, if the code docker
	// container is running for longer than the given timeout then the code is
	// rejected.
	CodeTimeout time.Duration
	// The max amount of timeout for the given compile code, if the compiling
	// is running for longer than the given timeout then the code is rejected.
	CompileTimeout time.Duration
	// The maximum amount of memory the container can use. If you set this
	// option, the minimum allowed value is 6m (6 megabytes). That is, you must
	// set the value to at least 6 megabytes.
	ContainerMemory memory.Memory
	// The maximum amount of memory allowed to be used by the code execution.
	// Ideally keep the container memory higher to allow the code to fully use
	// its full range.
	ExecutionMemory memory.Memory
	// The amount of memory this container is allowed to swap to disk.
	MemorySwap memory.Memory
}

var profiles = map[string]Profile{
	"development_linux": {
		AutoRemove:      true,
		CodeTimeout:     time.Second * 5,
		CompileTimeout:  time.Second * 20,
		ContainerMemory: memory.Gigabyte * 2,
		ExecutionMemory: memory.Gigabyte,
		Runtime:         GVisor,
	},
	"development_windows": {
		AutoRemove:      true,
		CodeTimeout:     time.Second * 5,
		CompileTimeout:  time.Second * 20,
		ContainerMemory: memory.Gigabyte * 2,
		ExecutionMemory: memory.Gigabyte,
		Runtime:         Default,
	},
	"production": {
		AutoRemove:      true,
		CodeTimeout:     time.Second,
		CompileTimeout:  time.Second * 10,
		ContainerMemory: memory.Gigabyte * 2,
		ExecutionMemory: memory.Gigabyte,
		Runtime:         GVisor,
	},
	"staging": {
		AutoRemove:      true,
		CodeTimeout:     time.Second * 2,
		CompileTimeout:  time.Second * 20,
		ContainerMemory: memory.Gigabyte * 2,
		ExecutionMemory: memory.Gigabyte,
		Runtime:         GVisor,
	},
}

func profileForDaemon(environment string, info system.Info) (Profile, error) {
	profileName := environment
	if environment == config.DevelopmentEnvironment {
		profileName = "development_linux"
		if info.OSType == "windows" {
			profileName = "development_windows"
		}
	}

	profile := profiles[profileName]
	if _, installed := info.Runtimes[string(GVisor)]; profile.Runtime == GVisor && !installed {
		if environment != config.DevelopmentEnvironment {
			return Profile{}, fmt.Errorf("%s requires Docker daemon to advertise the %q runtime", environment, GVisor)
		}
		profile.Runtime = Default
	}

	return profile, nil
}
