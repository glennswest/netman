package scanner

import (
	"bufio"
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gosnmp/gosnmp"
	"golang.org/x/crypto/ssh"

	"netman/config"
	"netman/models"
)

// SSH type aliases for clarity
type sshClientConfig = ssh.ClientConfig
type sshAuthMethod = ssh.AuthMethod

var sshPublicKeys = ssh.PublicKeys
var sshInsecureIgnoreHostKey = ssh.InsecureIgnoreHostKey
var sshDial = ssh.Dial

// uplinkPorts stores ports that are connected to other network devices (routers, switches, APs)
// These should be excluded from host switch/port tracking
type uplinkCache struct {
	mu      sync.RWMutex
	uplinks map[string]map[string]bool // switch name -> port name -> true
}

// SNMP OIDs for MAC address tables
const (
	// dot1dTpFdbAddress - MAC addresses in the forwarding database
	oidDot1dTpFdbAddress = ".1.3.6.1.2.1.17.4.3.1.1"
	// dot1dTpFdbPort - Port number for each MAC
	oidDot1dTpFdbPort = ".1.3.6.1.2.1.17.4.3.1.2"
	// dot1dBasePortIfIndex - Maps bridge port to interface index
	oidDot1dBasePortIfIndex = ".1.3.6.1.2.1.17.1.4.1.2"
	// ifName - Interface names
	oidIfName = ".1.3.6.1.2.1.31.1.1.1.1"
	// ifDescr - Interface descriptions (fallback)
	oidIfDescr = ".1.3.6.1.2.1.2.2.1.2"

	// Q-Bridge MIB for VLAN-aware switches
	oidDot1qTpFdbPort = ".1.3.6.1.2.1.17.7.1.2.2.1.2"
)

// Global uplink cache
var uplinkPortCache = &uplinkCache{
	uplinks: make(map[string]map[string]bool),
}

// SwitchScanner provides access to switch scanning functionality
type SwitchScanner struct {
	cfg      *config.Config
	db       *models.DB
	macCache sync.Map // switch name -> map[port][]mac
}

// NewSwitchScanner creates a new SwitchScanner instance
func NewSwitchScanner(cfg *config.Config, db *models.DB) *SwitchScanner {
	return &SwitchScanner{
		cfg: cfg,
		db:  db,
	}
}

// GetMACTableForSwitch returns the MAC table for a specific switch
// Returns map[portName][]macAddress
func (ss *SwitchScanner) GetMACTableForSwitch(switchName string) map[string][]string {
	if cached, ok := ss.macCache.Load(switchName); ok {
		return cached.(map[string][]string)
	}
	return nil
}

// StoreMACTable stores MAC table data for a switch
func (ss *SwitchScanner) StoreMACTable(switchName string, data map[string][]string) {
	ss.macCache.Store(switchName, data)
}

func (s *Scanner) switchScanLoop(ctx context.Context) {
	if len(s.cfg.Switches) == 0 {
		return
	}

	time.Sleep(20 * time.Second)

	// Discover uplinks before first switch scan
	s.discoverUplinks()
	s.scanAllSwitches()

	ticker := time.NewTicker(time.Duration(s.cfg.SwitchScanInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.discoverUplinks()
			s.scanAllSwitches()
		}
	}
}

// discoverUplinks queries MikroTik routers via SSH to find LLDP/MNDP neighbors
// and builds a list of uplink ports for each switch
func (s *Scanner) discoverUplinks() {
	s.db.AddLog("debug", "switch", "Discovering uplink ports via LLDP/MNDP")

	uplinkPortCache.mu.Lock()
	defer uplinkPortCache.mu.Unlock()

	// Clear old cache
	uplinkPortCache.uplinks = make(map[string]map[string]bool)

	// Query each router for neighbors
	for _, rc := range s.routers {
		client, err := s.getSSHClient(rc)
		if err != nil {
			s.db.AddLog("debug", "switch", fmt.Sprintf("Cannot get SSH client for %s: %v", rc.config.Name, err))
			continue
		}

		session, err := client.NewSession()
		if err != nil {
			continue
		}

		out, err := session.CombinedOutput("/ip/neighbor/print")
		session.Close()

		if err != nil {
			s.db.AddLog("debug", "switch", fmt.Sprintf("Failed to get neighbors from %s: %v", rc.config.Name, err))
			continue
		}

		// Parse neighbor output and extract interface -> identity mappings
		s.parseNeighborsForUplinks(string(out), rc.config.Name)
	}

	// Also query switches that are MikroTik devices
	for _, sw := range s.cfg.Switches {
		// Try to SSH to the switch
		key, err := loadPrivateKey(s.cfg.DefaultKeyFile)
		if err != nil {
			continue
		}

		sshConfig := &sshClientConfig{
			User: "admin",
			Auth: []sshAuthMethod{
				sshPublicKeys(key),
			},
			HostKeyCallback: sshInsecureIgnoreHostKey(),
			Timeout:         5 * time.Second,
		}

		client, err := sshDial("tcp", sw.Host+":22", sshConfig)
		if err != nil {
			s.db.AddLog("debug", "switch", fmt.Sprintf("Cannot SSH to switch %s: %v", sw.Name, err))
			continue
		}

		session, err := client.NewSession()
		if err != nil {
			client.Close()
			continue
		}

		out, err := session.CombinedOutput("/ip/neighbor/print")
		session.Close()
		client.Close()

		if err != nil {
			continue
		}

		s.parseNeighborsForUplinks(string(out), sw.Name)
	}

	// Log discovered uplinks
	for switchName, ports := range uplinkPortCache.uplinks {
		portList := make([]string, 0, len(ports))
		for port := range ports {
			portList = append(portList, port)
		}
		s.db.AddLog("debug", "switch", fmt.Sprintf("Switch %s uplink ports: %v", switchName, portList))
	}
}

// parseNeighborsForUplinks parses MikroTik neighbor output and marks uplink ports
func (s *Scanner) parseNeighborsForUplinks(output, deviceName string) {
	// MikroTik neighbor output format:
	// #  INTERFACE     ADDRESS        MAC-ADDRESS        IDENTITY
	// 0  ether4        192.168.1.253  18:FD:74:13:56:60  cap02.gw.lo
	//    bridge

	scanner := bufio.NewScanner(strings.NewReader(output))
	interfaceRe := regexp.MustCompile(`^\s*\d+\s+(\S+)\s+`)

	if uplinkPortCache.uplinks[deviceName] == nil {
		uplinkPortCache.uplinks[deviceName] = make(map[string]bool)
	}

	for scanner.Scan() {
		line := scanner.Text()
		if matches := interfaceRe.FindStringSubmatch(line); len(matches) > 1 {
			iface := matches[1]
			// Skip bridge interfaces themselves, we want physical ports
			if !strings.HasPrefix(iface, "bridge") {
				uplinkPortCache.uplinks[deviceName][iface] = true
			}
		}
	}
}

// isUplinkPort checks if a port on a switch is an uplink
func isUplinkPort(switchName, portName string) bool {
	uplinkPortCache.mu.RLock()
	defer uplinkPortCache.mu.RUnlock()

	if ports, ok := uplinkPortCache.uplinks[switchName]; ok {
		return ports[portName]
	}
	return false
}

func (s *Scanner) scanAllSwitches() {
	for _, sw := range s.cfg.Switches {
		s.db.AddLog("info", "switch", fmt.Sprintf("Scanning switch: %s (%s)", sw.Name, sw.Host))
		s.scanSwitch(sw)
	}
}

func (s *Scanner) scanSwitch(sw config.SwitchConfig) {
	// Save switch info to DB
	s.db.UpsertSwitch(&models.Switch{
		Name:      sw.Name,
		Host:      sw.Host,
		Community: sw.Community,
		Model:     sw.Model,
	})

	// Connect via SNMP
	snmp := &gosnmp.GoSNMP{
		Target:    sw.Host,
		Port:      161,
		Community: sw.Community,
		Version:   gosnmp.Version2c,
		Timeout:   time.Duration(10) * time.Second,
		Retries:   2,
	}

	if err := snmp.Connect(); err != nil {
		s.db.AddLog("error", "switch", fmt.Sprintf("SNMP connect to %s failed: %v", sw.Name, err))
		return
	}
	defer snmp.Conn.Close()

	// Get interface names
	ifNames := s.getInterfaceNames(snmp)

	// Get bridge port to interface mappings
	portToIfIndex := s.getBridgePortMappings(snmp)

	// Get MAC address table
	macTable := s.getMACAddressTable(snmp)

	s.db.AddLog("info", "switch", fmt.Sprintf("Switch %s: found %d MAC entries", sw.Name, len(macTable)))

	// Build port -> MAC list for auto-provisioner
	portMACTable := make(map[string][]string)

	// Update hosts with switch/port info
	skippedUplinks := 0
	updatedHosts := 0

	for mac, bridgePort := range macTable {
		ifIndex, ok := portToIfIndex[bridgePort]
		if !ok {
			ifIndex = bridgePort // Fallback to bridge port number
		}

		portName := fmt.Sprintf("%d", ifIndex)
		if name, ok := ifNames[ifIndex]; ok {
			portName = name
		}

		// Store in port MAC table for auto-provisioner
		normalizedMAC := normalizeMACForDB(mac)
		portMACTable[portName] = append(portMACTable[portName], normalizedMAC)

		// Skip uplink ports - these show upstream devices, not directly connected hosts
		if isUplinkPort(sw.Name, portName) {
			skippedUplinks++
			continue
		}

		// Update host record
		s.db.UpdateHostSwitchPort(normalizedMAC, sw.Name, portName)
		updatedHosts++
	}

	// Store MAC table for auto-provisioner
	if s.switchScanner != nil {
		s.switchScanner.StoreMACTable(sw.Name, portMACTable)
	}

	s.db.AddLog("debug", "switch", fmt.Sprintf("Switch %s: updated %d hosts, skipped %d on uplink ports", sw.Name, updatedHosts, skippedUplinks))
}

func (s *Scanner) getInterfaceNames(snmp *gosnmp.GoSNMP) map[int]string {
	names := make(map[int]string)

	// Try ifName first
	err := snmp.Walk(oidIfName, func(pdu gosnmp.SnmpPDU) error {
		idx := extractIndex(pdu.Name, oidIfName)
		if idx > 0 {
			if val, ok := pdu.Value.([]byte); ok {
				names[idx] = string(val)
			}
		}
		return nil
	})

	if err != nil || len(names) == 0 {
		// Fallback to ifDescr
		snmp.Walk(oidIfDescr, func(pdu gosnmp.SnmpPDU) error {
			idx := extractIndex(pdu.Name, oidIfDescr)
			if idx > 0 {
				if val, ok := pdu.Value.([]byte); ok {
					names[idx] = string(val)
				}
			}
			return nil
		})
	}

	return names
}

func (s *Scanner) getBridgePortMappings(snmp *gosnmp.GoSNMP) map[int]int {
	mappings := make(map[int]int)

	snmp.Walk(oidDot1dBasePortIfIndex, func(pdu gosnmp.SnmpPDU) error {
		bridgePort := extractIndex(pdu.Name, oidDot1dBasePortIfIndex)
		if bridgePort > 0 {
			switch v := pdu.Value.(type) {
			case int:
				mappings[bridgePort] = v
			case uint:
				mappings[bridgePort] = int(v)
			}
		}
		return nil
	})

	return mappings
}

func (s *Scanner) getMACAddressTable(snmp *gosnmp.GoSNMP) map[string]int {
	macTable := make(map[string]int)

	// Try standard bridge MIB first
	snmp.Walk(oidDot1dTpFdbPort, func(pdu gosnmp.SnmpPDU) error {
		mac := extractMACFromOID(pdu.Name, oidDot1dTpFdbPort)
		if mac != "" {
			switch v := pdu.Value.(type) {
			case int:
				macTable[mac] = v
			case uint:
				macTable[mac] = int(v)
			}
		}
		return nil
	})

	// If no results, try Q-Bridge MIB (VLAN-aware switches)
	if len(macTable) == 0 {
		snmp.Walk(oidDot1qTpFdbPort, func(pdu gosnmp.SnmpPDU) error {
			mac := extractMACFromQBridgeOID(pdu.Name, oidDot1qTpFdbPort)
			if mac != "" {
				switch v := pdu.Value.(type) {
				case int:
					macTable[mac] = v
				case uint:
					macTable[mac] = int(v)
				}
			}
			return nil
		})
	}

	return macTable
}

func extractIndex(oid, prefix string) int {
	if !strings.HasPrefix(oid, prefix) {
		return 0
	}
	suffix := strings.TrimPrefix(oid, prefix+".")
	var idx int
	fmt.Sscanf(suffix, "%d", &idx)
	return idx
}

func extractMACFromOID(oid, prefix string) string {
	if !strings.HasPrefix(oid, prefix) {
		return ""
	}
	suffix := strings.TrimPrefix(oid, prefix+".")
	parts := strings.Split(suffix, ".")
	if len(parts) != 6 {
		return ""
	}

	var mac []string
	for _, p := range parts {
		var b int
		fmt.Sscanf(p, "%d", &b)
		mac = append(mac, fmt.Sprintf("%02x", b))
	}
	return strings.Join(mac, ":")
}

func extractMACFromQBridgeOID(oid, prefix string) string {
	if !strings.HasPrefix(oid, prefix) {
		return ""
	}
	suffix := strings.TrimPrefix(oid, prefix+".")
	parts := strings.Split(suffix, ".")
	// Q-Bridge format: vlanId.mac[0].mac[1]...mac[5]
	if len(parts) < 7 {
		return ""
	}
	// Skip VLAN ID (first part)
	macParts := parts[1:7]

	var mac []string
	for _, p := range macParts {
		var b int
		fmt.Sscanf(p, "%d", &b)
		mac = append(mac, fmt.Sprintf("%02x", b))
	}
	return strings.Join(mac, ":")
}

func normalizeMACForDB(mac string) string {
	return strings.ToLower(mac)
}

// TriggerSwitchScan triggers a manual switch scan
func (s *Scanner) TriggerSwitchScan() {
	go s.scanAllSwitches()
}

// SwitchPortInfo holds information about a switch port
type SwitchPortInfo struct {
	Port      string   `json:"port"`
	IfIndex   int      `json:"if_index"`
	IsUp      bool     `json:"is_up"`
	IsUplink  bool     `json:"is_uplink"`
	MACs      []string `json:"macs,omitempty"`
	Hosts     []PortHostInfo `json:"hosts,omitempty"`
}

// PortHostInfo holds host information for a port
type PortHostInfo struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	DNSName  string `json:"dns_name,omitempty"`
	IsOnline bool   `json:"is_online"`
}

// GetSwitchPorts returns detailed port information for a switch
func (s *Scanner) GetSwitchPorts(switchName string) ([]SwitchPortInfo, error) {
	var swConfig *config.SwitchConfig
	for _, sw := range s.cfg.Switches {
		if sw.Name == switchName {
			swConfig = &sw
			break
		}
	}
	if swConfig == nil {
		return nil, fmt.Errorf("switch not found: %s", switchName)
	}

	// Connect via SNMP
	snmp := &gosnmp.GoSNMP{
		Target:    swConfig.Host,
		Port:      161,
		Community: swConfig.Community,
		Version:   gosnmp.Version2c,
		Timeout:   time.Duration(10) * time.Second,
		Retries:   2,
	}

	if err := snmp.Connect(); err != nil {
		return nil, fmt.Errorf("SNMP connect failed: %v", err)
	}
	defer snmp.Conn.Close()

	// Get interface names and status
	ifNames := s.getInterfaceNames(snmp)
	ifStatus := s.getInterfaceStatus(snmp)

	// Get port to interface mappings
	portToIfIndex := s.getBridgePortMappings(snmp)

	// Get MAC table
	macTable := s.getMACAddressTable(snmp)

	// Build port -> MAC list
	portMACs := make(map[int][]string)
	for mac, bridgePort := range macTable {
		ifIndex := bridgePort
		if idx, ok := portToIfIndex[bridgePort]; ok {
			ifIndex = idx
		}
		portMACs[ifIndex] = append(portMACs[ifIndex], normalizeMACForDB(mac))
	}

	// Build port info list
	var ports []SwitchPortInfo
	for ifIndex, name := range ifNames {
		// Skip loopback and bridge interfaces
		if name == "lo" || strings.HasPrefix(name, "bridge") {
			continue
		}

		isUp := ifStatus[ifIndex]
		isUplink := isUplinkPort(switchName, name)
		macs := portMACs[ifIndex]

		// Get host info for each MAC
		var hosts []PortHostInfo
		for _, mac := range macs {
			host, err := s.db.GetHostByMAC(mac)
			if err == nil && host != nil {
				hosts = append(hosts, PortHostInfo{
					MAC:      mac,
					IP:       host.IPAddress,
					Hostname: host.Hostname,
					DNSName:  host.DNSName,
					IsOnline: host.IsOnline,
				})
			} else {
				hosts = append(hosts, PortHostInfo{MAC: mac})
			}
		}

		ports = append(ports, SwitchPortInfo{
			Port:     name,
			IfIndex:  ifIndex,
			IsUp:     isUp,
			IsUplink: isUplink,
			MACs:     macs,
			Hosts:    hosts,
		})
	}

	// Sort by interface name
	sort.Slice(ports, func(i, j int) bool {
		return ports[i].Port < ports[j].Port
	})

	return ports, nil
}

func (s *Scanner) getInterfaceStatus(snmp *gosnmp.GoSNMP) map[int]bool {
	status := make(map[int]bool)

	// ifOperStatus OID
	const oidIfOperStatus = ".1.3.6.1.2.1.2.2.1.8"

	snmp.Walk(oidIfOperStatus, func(pdu gosnmp.SnmpPDU) error {
		idx := extractIndex(pdu.Name, oidIfOperStatus)
		if idx > 0 {
			// 1 = up, 2 = down
			switch v := pdu.Value.(type) {
			case int:
				status[idx] = v == 1
			case uint:
				status[idx] = v == 1
			}
		}
		return nil
	})

	return status
}
