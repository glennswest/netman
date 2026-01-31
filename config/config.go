package config

import (
	"encoding/json"
	"os"
	"strconv"
)

type RouterConfig struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	User      string `json:"user"`
	KeyFile   string `json:"key_file"`
	DNSServer string `json:"dns_server,omitempty"`
}

type SwitchConfig struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	Community string `json:"community"`
	Model     string `json:"model,omitempty"`
}

type Config struct {
	// Server
	Port int

	// Database
	DatabasePath string

	// Routers - multiple router support
	Routers []RouterConfig

	// Switches - for MAC address table lookups
	Switches []SwitchConfig

	// Default SSH key file (used if not specified per router)
	DefaultKeyFile string

	// Default DNS server (used if not specified per router)
	DefaultDNSServer string

	// Default SNMP community
	DefaultSNMPCommunity string

	// Scan intervals (seconds)
	DHCPScanInterval   int
	PingScanInterval   int
	DNSCheckInterval   int
	SwitchScanInterval int

	// Static networks (in addition to auto-discovered)
	StaticNetworks []string
}

func Load() *Config {
	cfg := &Config{
		Port:                 getEnvInt("PORT", 80),
		DatabasePath:         getEnv("DATABASE_PATH", "/data/netman.db"),
		DefaultKeyFile:       getEnv("SSH_KEY_FILE", "/root/.ssh/id_rsa"),
		DefaultDNSServer:     getEnv("DNS_SERVER", "dnsx.gw.lo"),
		DefaultSNMPCommunity: getEnv("SNMP_COMMUNITY", "public"),
		DHCPScanInterval:     getEnvInt("DHCP_SCAN_INTERVAL", 300),
		PingScanInterval:     getEnvInt("PING_SCAN_INTERVAL", 60),
		DNSCheckInterval:     getEnvInt("DNS_CHECK_INTERVAL", 300),
		SwitchScanInterval:   getEnvInt("SWITCH_SCAN_INTERVAL", 300),
	}

	// Load routers from ROUTERS_CONFIG env var (JSON) or individual env vars
	if routersJSON := os.Getenv("ROUTERS_CONFIG"); routersJSON != "" {
		var routers []RouterConfig
		if err := json.Unmarshal([]byte(routersJSON), &routers); err == nil {
			cfg.Routers = routers
		}
	}

	// Fallback to single router config from env vars
	if len(cfg.Routers) == 0 {
		routerHost := getEnv("ROUTER_HOST", "")
		if routerHost != "" {
			cfg.Routers = append(cfg.Routers, RouterConfig{
				Name:      getEnv("ROUTER_NAME", "main"),
				Host:      routerHost,
				User:      getEnv("ROUTER_USER", "admin"),
				KeyFile:   cfg.DefaultKeyFile,
				DNSServer: cfg.DefaultDNSServer,
			})
		}
	}

	// Load routers and switches from config file if it exists
	if configFile := getEnv("CONFIG_FILE", "/data/config.json"); configFile != "" {
		if data, err := os.ReadFile(configFile); err == nil {
			var fileConfig struct {
				Routers        []RouterConfig `json:"routers"`
				Switches       []SwitchConfig `json:"switches"`
				StaticNetworks []string       `json:"static_networks"`
				DNSServer      string         `json:"dns_server"`
			}
			if err := json.Unmarshal(data, &fileConfig); err == nil {
				if len(fileConfig.Routers) > 0 {
					cfg.Routers = fileConfig.Routers
				}
				if len(fileConfig.Switches) > 0 {
					cfg.Switches = fileConfig.Switches
				}
				cfg.StaticNetworks = fileConfig.StaticNetworks
				if fileConfig.DNSServer != "" {
					cfg.DefaultDNSServer = fileConfig.DNSServer
				}
			}
		}
	}

	// Apply defaults to routers
	for i := range cfg.Routers {
		if cfg.Routers[i].KeyFile == "" {
			cfg.Routers[i].KeyFile = cfg.DefaultKeyFile
		}
		if cfg.Routers[i].DNSServer == "" {
			cfg.Routers[i].DNSServer = cfg.DefaultDNSServer
		}
	}

	// Apply defaults to switches
	for i := range cfg.Switches {
		if cfg.Switches[i].Community == "" {
			cfg.Switches[i].Community = cfg.DefaultSNMPCommunity
		}
	}

	return cfg
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}
