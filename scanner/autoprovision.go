package scanner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"

	"netman/models"
)

// AutoProvisioner handles automatic server provisioning when new servers are detected
type AutoProvisioner struct {
	db            *models.DB
	dnsServer     string
	mu            sync.Mutex
	provisioning  map[string]bool // MAC -> currently provisioning
	provisioned   map[string]bool // MAC -> successfully provisioned
	switchScanner *SwitchScanner
}

// ServerPortMapping maps switch ports to server configurations
type ServerPortMapping struct {
	Port       string // e.g., "sfp-sfpplus1"
	ServerNum  int    // e.g., 1, 2, 3
	ServerName string // e.g., "server1"
	G10IP_A    string // Primary "a" interface: 192.168.10.10-17
	G10IP_B    string // Secondary "b" interface: 192.168.10.20-27
	G11IP      string // IPMI interface: 192.168.11.10-17
}

// BaremetalResponse is the combined response from baremetalservices API
type BaremetalResponse struct {
	Hostname   string
	Interfaces []BaremetalInterface
	IPMI       BaremetalIPMI
}

// BaremetalInterface represents a network interface from baremetalservices
type BaremetalInterface struct {
	Name   string `json:"name"`
	MAC    string `json:"mac"`
	IPv4   string `json:"ipv4"`
	State  string `json:"state"`
	Driver string `json:"driver"`
}

// BaremetalIPMI represents IPMI info from baremetalservices
type BaremetalIPMI struct {
	IP  string `json:"ip_address"`
	MAC string `json:"mac_address"`
}

// baremetalNetworkResponse is the API response from /network
type baremetalNetworkResponse struct {
	Status string               `json:"status"`
	Data   []BaremetalInterface `json:"data"`
}

// baremetalMacsResponse is the API response from /macs
type baremetalMacsResponse struct {
	Status string            `json:"status"`
	Data   map[string]string `json:"data"`
}

// baremetalIPMIResponse is the API response from /ipmi
type baremetalIPMIResponse struct {
	Status string        `json:"status"`
	Data   BaremetalIPMI `json:"data"`
}

// baremetalSystemResponse is the API response from /system
type baremetalSystemResponse struct {
	Status string `json:"status"`
	Data   struct {
		Hostname string `json:"hostname"`
	} `json:"data"`
}

// IPMIConfigRequest is the request to configure IPMI via baremetalservices
type IPMIConfigRequest struct {
	IP       string `json:"ip"`
	Netmask  string `json:"netmask"`
	Gateway  string `json:"gateway"`
	Username string `json:"username"`
	Password string `json:"password"`
	SetTime  bool   `json:"set_time"`
}

// Default IPMI credentials - should be configurable
const (
	defaultIPMIUser     = "admin"
	defaultIPMIPassword = "admin"
)

// Port mapping for switch10 (MikroTik CRS312 or similar with SFP+ ports)
// Each server uses two ports - one for "a" (primary/Intel) and one for "b" (secondary) interface
// The mapping assumes servers are cabled with "a" on odd ports and "b" on even ports
// IP pattern: server N uses .10+N-1 for "a", .20+N-1 for "b", .10+N-1 on g11 for IPMI
//
// Current cabling appears to be:
// sfp-sfpplus1 = server1b, sfp-sfpplus2 = server1a
// sfp-sfpplus3 = server2b, sfp-sfpplus4 = server2a
// etc.
//
// For auto-discovery, we map ANY port to a server number based on the port
// and then use baremetalservices to identify which interface it is

var portToServerMap = map[string]ServerPortMapping{
	// Server 1: a=.10, b=.20, ipmi=.10
	"sfp-sfpplus1":  {Port: "sfp-sfpplus1", ServerNum: 1, ServerName: "server1", G10IP_A: "192.168.10.10", G10IP_B: "192.168.10.20", G11IP: "192.168.11.10"},
	"sfp-sfpplus2":  {Port: "sfp-sfpplus2", ServerNum: 1, ServerName: "server1", G10IP_A: "192.168.10.10", G10IP_B: "192.168.10.20", G11IP: "192.168.11.10"},
	// Server 2: a=.11, b=.21, ipmi=.11
	"sfp-sfpplus3":  {Port: "sfp-sfpplus3", ServerNum: 2, ServerName: "server2", G10IP_A: "192.168.10.11", G10IP_B: "192.168.10.21", G11IP: "192.168.11.11"},
	"sfp-sfpplus4":  {Port: "sfp-sfpplus4", ServerNum: 2, ServerName: "server2", G10IP_A: "192.168.10.11", G10IP_B: "192.168.10.21", G11IP: "192.168.11.11"},
	// Server 3: a=.12, b=.22, ipmi=.12
	"sfp-sfpplus5":  {Port: "sfp-sfpplus5", ServerNum: 3, ServerName: "server3", G10IP_A: "192.168.10.12", G10IP_B: "192.168.10.22", G11IP: "192.168.11.12"},
	"sfp-sfpplus6":  {Port: "sfp-sfpplus6", ServerNum: 3, ServerName: "server3", G10IP_A: "192.168.10.12", G10IP_B: "192.168.10.22", G11IP: "192.168.11.12"},
	// Server 4: a=.13, b=.23, ipmi=.13
	"sfp-sfpplus7":  {Port: "sfp-sfpplus7", ServerNum: 4, ServerName: "server4", G10IP_A: "192.168.10.13", G10IP_B: "192.168.10.23", G11IP: "192.168.11.13"},
	"sfp-sfpplus8":  {Port: "sfp-sfpplus8", ServerNum: 4, ServerName: "server4", G10IP_A: "192.168.10.13", G10IP_B: "192.168.10.23", G11IP: "192.168.11.13"},
	// Server 5: a=.14, b=.24, ipmi=.14
	"sfp-sfpplus9":  {Port: "sfp-sfpplus9", ServerNum: 5, ServerName: "server5", G10IP_A: "192.168.10.14", G10IP_B: "192.168.10.24", G11IP: "192.168.11.14"},
	"sfp-sfpplus10": {Port: "sfp-sfpplus10", ServerNum: 5, ServerName: "server5", G10IP_A: "192.168.10.14", G10IP_B: "192.168.10.24", G11IP: "192.168.11.14"},
	// Server 6: a=.15, b=.25, ipmi=.15
	"sfp-sfpplus11": {Port: "sfp-sfpplus11", ServerNum: 6, ServerName: "server6", G10IP_A: "192.168.10.15", G10IP_B: "192.168.10.25", G11IP: "192.168.11.15"},
	"sfp-sfpplus12": {Port: "sfp-sfpplus12", ServerNum: 6, ServerName: "server6", G10IP_A: "192.168.10.15", G10IP_B: "192.168.10.25", G11IP: "192.168.11.15"},
	// Server 7: a=.16, b=.26, ipmi=.16
	"sfp-sfpplus13": {Port: "sfp-sfpplus13", ServerNum: 7, ServerName: "server7", G10IP_A: "192.168.10.16", G10IP_B: "192.168.10.26", G11IP: "192.168.11.16"},
	"sfp-sfpplus14": {Port: "sfp-sfpplus14", ServerNum: 7, ServerName: "server7", G10IP_A: "192.168.10.16", G10IP_B: "192.168.10.26", G11IP: "192.168.11.16"},
	// Server 8: a=.17, b=.27, ipmi=.17
	"sfp-sfpplus15": {Port: "sfp-sfpplus15", ServerNum: 8, ServerName: "server8", G10IP_A: "192.168.10.17", G10IP_B: "192.168.10.27", G11IP: "192.168.11.17"},
	"sfp-sfpplus16": {Port: "sfp-sfpplus16", ServerNum: 8, ServerName: "server8", G10IP_A: "192.168.10.17", G10IP_B: "192.168.10.27", G11IP: "192.168.11.17"},
}

func NewAutoProvisioner(db *models.DB, dnsServer string, switchScanner *SwitchScanner) *AutoProvisioner {
	return &AutoProvisioner{
		db:            db,
		dnsServer:     dnsServer,
		provisioning:  make(map[string]bool),
		provisioned:   make(map[string]bool),
		switchScanner: switchScanner,
	}
}

// Infrastructure MAC prefixes to ignore (MikroTik, etc.)
var infrastructureMACs = []string{
	"04:f4:1c", // MikroTik
	"18:fd:74", // MikroTik
	"64:d1:54", // MikroTik
	"c4:ad:34", // MikroTik
	"e4:8d:8c", // MikroTik
	"2c:c8:1b", // MikroTik
	"d4:01:c3", // MikroTik
	"00:0c:42", // MikroTik
	"b8:69:f4", // MikroTik
}

func isInfrastructureMAC(mac string) bool {
	mac = strings.ToLower(mac)
	for _, prefix := range infrastructureMACs {
		if strings.HasPrefix(mac, prefix) {
			return true
		}
	}
	return false
}

// CheckForNewServers checks switch10 for new MACs on server ports
func (ap *AutoProvisioner) CheckForNewServers() {
	ap.db.AddLog("debug", "autoprovision", "Checking for new servers on switch10")

	// Get MAC table from switch10
	macTable := ap.switchScanner.GetMACTableForSwitch("switch10")
	if macTable == nil {
		ap.db.AddLog("debug", "autoprovision", "No MAC table available for switch10 yet")
		return
	}

	ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Got MAC table for switch10 with %d ports", len(macTable)))

	for port, macs := range macTable {
		mapping, ok := portToServerMap[port]
		if !ok {
			continue // Not a server port
		}

		for _, mac := range macs {
			mac = strings.ToLower(mac)

			// Skip infrastructure MACs (switches, APs, etc.)
			if isInfrastructureMAC(mac) {
				continue
			}

			ap.mu.Lock()
			alreadyProvisioning := ap.provisioning[mac]
			alreadyProvisioned := ap.provisioned[mac]
			ap.mu.Unlock()

			if alreadyProvisioning || alreadyProvisioned {
				continue
			}

			// Check if this MAC is already known in our database with DNS set up
			host, err := ap.db.GetHostByMAC(mac)
			if err == nil && host != nil && host.DNSName != "" {
				ap.mu.Lock()
				ap.provisioned[mac] = true
				ap.mu.Unlock()
				continue
			}

			// New server detected - start provisioning
			log.Infof("Auto-provisioner: new server detected on %s port %s, MAC %s -> %s",
				"switch10", port, mac, mapping.ServerName)

			ap.mu.Lock()
			ap.provisioning[mac] = true
			ap.mu.Unlock()

			go ap.provisionServer(mac, mapping)
		}
	}
}

func (ap *AutoProvisioner) provisionServer(mac string, mapping ServerPortMapping) {
	defer func() {
		ap.mu.Lock()
		delete(ap.provisioning, mac)
		ap.mu.Unlock()
	}()

	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Starting provisioning for %s (MAC: %s, Port: %s)",
		mapping.ServerName, mac, mapping.Port))

	ap.db.AddActivity(&models.Activity{
		EventType: "provision_start",
		IPAddress: mapping.G10IP_A,
		Network:   "192.168.10.0/24",
		Message:   fmt.Sprintf("Auto-provisioning started for %s", mapping.ServerName),
	})

	// Step 1: Find the current IP of this MAC (it got a dynamic DHCP address)
	currentIP := ap.findIPByMAC(mac)
	if currentIP == "" {
		ap.db.AddLog("warning", "autoprovision", fmt.Sprintf("Cannot find current IP for MAC %s, will retry later", mac))
		return
	}

	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Found %s at current IP %s (MAC: %s)", mapping.ServerName, currentIP, mac))

	// Step 2: Wait for baremetalservices to become available (with retries)
	var bmInfo *BaremetalResponse
	var err error

	maxRetries := 30 // 30 retries * 30 seconds = 15 minutes max wait
	for i := 0; i < maxRetries; i++ {
		ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Waiting for baremetalservices on %s at %s (attempt %d/%d)",
			mapping.ServerName, currentIP, i+1, maxRetries))

		bmInfo, err = ap.getBaremetalInfo(currentIP)
		if err == nil {
			break
		}

		log.Debugf("Auto-provisioner: baremetalservices not ready on %s: %v", currentIP, err)
		time.Sleep(30 * time.Second)

		// Re-check the IP in case it changed (server rebooted)
		newIP := ap.findIPByMAC(mac)
		if newIP != "" && newIP != currentIP {
			ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Server %s IP changed from %s to %s", mapping.ServerName, currentIP, newIP))
			currentIP = newIP
		}
	}

	if bmInfo == nil {
		ap.db.AddLog("error", "autoprovision", fmt.Sprintf("Baremetalservices never became available for %s after %d attempts",
			mapping.ServerName, maxRetries))
		return
	}

	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Baremetalservices responded for %s: %d interfaces",
		mapping.ServerName, len(bmInfo.Interfaces)))

	// Step 3: Configure both ethernet interfaces (DHCP reservations and DNS)
	if err := ap.setupAllInterfaces(bmInfo, mapping); err != nil {
		ap.db.AddLog("error", "autoprovision", fmt.Sprintf("Failed to setup interfaces for %s: %v", mapping.ServerName, err))
		return
	}

	// Step 4: Configure IPMI first (so we can use it to power cycle)
	if err := ap.configureIPMI(mapping, currentIP); err != nil {
		ap.db.AddLog("error", "autoprovision", fmt.Sprintf("Failed to configure IPMI for %s: %v", mapping.ServerName, err))
		// Don't return - try to continue with reboot anyway
	}

	// Step 5: Power cycle via local IPMI to pick up reserved IPs
	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Power cycling %s via IPMI to apply DHCP reservations", mapping.ServerName))
	ap.powerCycleServer(currentIP)

	// Wait for server to come back at the reserved IP
	newIP := mapping.G10IP_A
	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Waiting for %s to PXE boot at %s", mapping.ServerName, newIP))
	if !ap.waitForServer(newIP, 180) {
		ap.db.AddLog("error", "autoprovision", fmt.Sprintf("Server %s did not come back at %s after power cycle", mapping.ServerName, newIP))
		return
	}

	// Mark as successfully provisioned
	ap.mu.Lock()
	ap.provisioned[mac] = true
	ap.mu.Unlock()

	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Successfully provisioned %s", mapping.ServerName))
	ap.db.AddActivity(&models.Activity{
		EventType: "provision_complete",
		IPAddress: mapping.G10IP_A,
		Network:   "192.168.10.0/24",
		Message:   fmt.Sprintf("Auto-provisioning completed for %s", mapping.ServerName),
	})

	// Notify other services about the new/updated server
	ap.notifyServices()
}

// notifyServices tells pxemanager and console to refresh their host data
func (ap *AutoProvisioner) notifyServices() {
	client := &http.Client{Timeout: 5 * time.Second}

	// Notify PXE Manager to lookup hostnames and auto-configure IPMI
	go func() {
		// First lookup hostnames
		resp, err := client.Post("http://pxe.g10.lo:8080/api/hosts/lookup-hostnames", "application/json", nil)
		if err != nil {
			ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Failed to notify pxemanager (hostnames): %v", err))
		} else {
			resp.Body.Close()
		}

		// Then auto-configure IPMI
		resp, err = client.Post("http://pxe.g10.lo:8080/api/hosts/auto-configure", "application/json", nil)
		if err != nil {
			ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Failed to notify pxemanager (auto-configure): %v", err))
		} else {
			resp.Body.Close()
		}

		ap.db.AddLog("debug", "autoprovision", "Notified pxemanager to refresh hostnames and auto-configure IPMI")
	}()

	// Notify Console to refresh server list from netman
	go func() {
		resp, err := client.Post("http://console.g11.lo/api/refresh", "application/json", nil)
		if err != nil {
			ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Failed to notify console: %v", err))
			return
		}
		resp.Body.Close()
		ap.db.AddLog("debug", "autoprovision", "Notified console to refresh server list")
	}()
}

func (ap *AutoProvisioner) findIPByMAC(mac string) string {
	// Look up the current IP for this MAC from the hosts database
	host, err := ap.db.GetHostByMAC(mac)
	if err == nil && host != nil {
		return host.IPAddress
	}

	// If not in database, try to find via ARP or DHCP lease lookup
	// For now, return empty and let the caller handle it
	return ""
}

func (ap *AutoProvisioner) getBaremetalInfo(ip string) (*BaremetalResponse, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	baseURL := fmt.Sprintf("http://%s:8080", ip)

	// Get network interfaces
	resp, err := client.Get(baseURL + "/network")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status from /network: %d", resp.StatusCode)
	}

	var netResp baremetalNetworkResponse
	if err := json.NewDecoder(resp.Body).Decode(&netResp); err != nil {
		return nil, fmt.Errorf("failed to decode /network response: %v", err)
	}

	info := &BaremetalResponse{
		Interfaces: netResp.Data,
	}

	// Try to get IPMI MAC from /macs endpoint
	macsResp, err := client.Get(baseURL + "/macs")
	if err == nil {
		defer macsResp.Body.Close()
		var macs baremetalMacsResponse
		if err := json.NewDecoder(macsResp.Body).Decode(&macs); err == nil {
			if ipmiMAC, ok := macs.Data["ipmi"]; ok {
				info.IPMI.MAC = ipmiMAC
			}
		}
	}

	// Try to get hostname from /system endpoint
	sysResp, err := client.Get(baseURL + "/system")
	if err == nil {
		defer sysResp.Body.Close()
		var sys baremetalSystemResponse
		if err := json.NewDecoder(sysResp.Body).Decode(&sys); err == nil {
			info.Hostname = sys.Data.Hostname
		}
	}

	return info, nil
}

func (ap *AutoProvisioner) setupAllInterfaces(bmInfo *BaremetalResponse, mapping ServerPortMapping) error {
	// Process each interface from baremetalservices
	for _, iface := range bmInfo.Interfaces {
		mac := strings.ToLower(iface.MAC)

		// Skip loopback and virtual interfaces
		if iface.Name == "lo" || strings.HasPrefix(iface.Name, "veth") || strings.HasPrefix(iface.Name, "docker") || strings.HasPrefix(iface.Name, "br-") {
			continue
		}

		// Skip interfaces that are down (except eth1 which may be down until configured)
		if iface.State != "up" && iface.Name != "eth1" {
			continue
		}

		// Determine if this is the primary "a" interface or secondary "b" interface
		isPrimary := isLikelyPrimaryInterface(iface)

		var targetIP, dnsName string
		if isPrimary {
			targetIP = mapping.G10IP_A
			dnsName = mapping.ServerName + ".g10.lo"
			ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Configuring primary interface %s (MAC: %s) for %s -> %s",
				iface.Name, mac, mapping.ServerName, targetIP))
		} else {
			targetIP = mapping.G10IP_B
			dnsName = mapping.ServerName + "b.g10.lo"
			ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Configuring secondary interface %s (MAC: %s) for %s -> %s",
				iface.Name, mac, mapping.ServerName, targetIP))
		}

		// Create DHCP reservation
		if err := ap.createDHCPReservation(targetIP, mac, dnsName, "dhcp10"); err != nil {
			ap.db.AddLog("warning", "autoprovision", fmt.Sprintf("Failed to create DHCP reservation for %s: %v", dnsName, err))
		}

		// Create DNS A record
		if err := ap.createDNSRecord(dnsName, "A", targetIP); err != nil {
			ap.db.AddLog("warning", "autoprovision", fmt.Sprintf("Failed to create DNS record for %s: %v", dnsName, err))
		}

		// Create reverse PTR record
		if err := ap.createReverseDNS(targetIP, dnsName); err != nil {
			ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("Failed to create reverse DNS for %s: %v", targetIP, err))
		}

		// Delete any stale entries for this MAC with different IPs
		ap.cleanupStaleEntries(mac, targetIP)

		// Add to hosts database
		now := time.Now()
		host := &models.Host{
			IPAddress:          targetIP,
			MACAddress:         mac,
			Hostname:           mapping.ServerName,
			DNSName:            dnsName,
			Network:            "192.168.10.0/24",
			HasDHCPReservation: true,
			HasDNSEntry:        true,
			FirstSeen:          now,
			LastSeen:           &now,
			Source:             "autoprovision",
		}
		ap.db.UpsertHost(host)
	}

	return nil
}

// powerCycleServer uses local ipmitool to power cycle the server
func (ap *AutoProvisioner) powerCycleServer(ip string) {
	// Use SSH to run ipmitool chassis power cycle on the server itself
	cmd := fmt.Sprintf("ssh -o StrictHostKeyChecking=no -o ConnectTimeout=5 root@%s 'ipmitool chassis power cycle'", ip)
	exec.Command("sh", "-c", cmd).Run()
}

// waitForServer waits for a server to become reachable at the given IP
func (ap *AutoProvisioner) waitForServer(ip string, timeoutSeconds int) bool {
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)

	for time.Now().Before(deadline) {
		resp, err := client.Get(fmt.Sprintf("http://%s:8080/", ip))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(10 * time.Second)
	}
	return false
}

// cleanupStaleEntries deletes host entries for a MAC that have different IPs (old dynamic addresses)
func (ap *AutoProvisioner) cleanupStaleEntries(mac, correctIP string) {
	// Check g10 network for stale entries
	hosts, err := ap.db.GetHosts("192.168.10.0/24")
	if err != nil {
		return
	}

	for _, h := range hosts {
		if strings.EqualFold(h.MACAddress, mac) && h.IPAddress != correctIP {
			ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Deleting stale entry: %s (MAC %s moved to %s)", h.IPAddress, mac, correctIP))
			ap.db.DeleteHost(h.ID)
		}
	}
}

func (ap *AutoProvisioner) configureIPMI(mapping ServerPortMapping, currentServerIP string) error {
	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("Resetting IPMI for %s (will get %s via DHCP)", mapping.ServerName, mapping.G11IP))

	client := &http.Client{Timeout: 120 * time.Second}

	// Call /ipmi/reset to reset IPMI to admin/admin with DHCP
	// The IPMI will then get its reserved IP from DHCP
	var lastErr error
	for i := 0; i < 3; i++ {
		resp, err := client.Post(
			fmt.Sprintf("http://%s:8080/ipmi/reset", currentServerIP),
			"application/json",
			nil,
		)
		if err != nil {
			lastErr = err
			ap.db.AddLog("debug", "autoprovision", fmt.Sprintf("IPMI reset attempt %d failed: %v", i+1, err))
			time.Sleep(10 * time.Second)
			continue
		}
		resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			ap.db.AddLog("info", "autoprovision", fmt.Sprintf("IPMI reset for %s", mapping.ServerName))

			// Setup g11 DNS and DHCP for IPMI
			return ap.setupIPMINetwork(mapping, currentServerIP)
		}

		lastErr = fmt.Errorf("IPMI reset returned status %d", resp.StatusCode)
		time.Sleep(10 * time.Second)
	}

	return lastErr
}

func (ap *AutoProvisioner) setupIPMINetwork(mapping ServerPortMapping, currentServerIP string) error {
	// We need to get the IPMI MAC address from baremetalservices
	bmInfo, err := ap.getBaremetalInfo(currentServerIP)
	if err != nil {
		return fmt.Errorf("failed to get baremetal info for IPMI MAC: %v", err)
	}

	ipmiMAC := bmInfo.IPMI.MAC
	if ipmiMAC == "" {
		// Try to get it another way - IPMI MAC is often derived from main MAC
		ap.db.AddLog("warning", "autoprovision", fmt.Sprintf("No IPMI MAC found for %s, skipping DHCP reservation", mapping.ServerName))
	} else {
		ipmiMAC = strings.ToLower(ipmiMAC)

		// Create DHCP reservation on dhcp11 (g11 network)
		if err := ap.createDHCPReservation(mapping.G11IP, ipmiMAC, mapping.ServerName+"-ipmi", "dhcp11"); err != nil {
			log.Warnf("Failed to create IPMI DHCP reservation: %v", err)
		}
	}

	// Create DNS records for IPMI
	ipmiName := mapping.ServerName + ".g11.lo" // Using same name on g11 for IPMI
	if err := ap.createDNSRecord(ipmiName, "A", mapping.G11IP); err != nil {
		return fmt.Errorf("failed to create IPMI DNS record: %v", err)
	}

	// Create reverse PTR
	if err := ap.createReverseDNS(mapping.G11IP, ipmiName); err != nil {
		log.Warnf("Failed to create IPMI reverse DNS: %v", err)
	}

	// Add to hosts database
	now := time.Now()
	host := &models.Host{
		IPAddress:          mapping.G11IP,
		MACAddress:         ipmiMAC,
		Hostname:           mapping.ServerName,
		DNSName:            ipmiName,
		Network:            "192.168.11.0/24",
		HasDHCPReservation: ipmiMAC != "",
		HasDNSEntry:        true,
		FirstSeen:          now,
		LastSeen:           &now,
		Source:             "autoprovision:ipmi",
	}
	ap.db.UpsertHost(host)

	ap.db.AddLog("info", "autoprovision", fmt.Sprintf("IPMI network configured for %s: %s", mapping.ServerName, mapping.G11IP))

	return nil
}

func (ap *AutoProvisioner) createDHCPReservation(ip, mac, comment, server string) error {
	mac = strings.ToUpper(mac)

	// First, remove any dynamic leases for this MAC (to avoid duplicates)
	removeDynamicCmd := fmt.Sprintf("/ip/dhcp-server/lease/remove [find where mac-address=%s and dynamic=yes]", mac)
	ap.runRouterCommand("192.168.1.88", removeDynamicCmd) // Ignore errors - may not exist

	// Also remove any dynamic lease at this IP address
	removeIPCmd := fmt.Sprintf("/ip/dhcp-server/lease/remove [find where address=%s and dynamic=yes]", ip)
	ap.runRouterCommand("192.168.1.88", removeIPCmd) // Ignore errors

	// Check if reservation already exists for this MAC
	checkCmd := fmt.Sprintf("/ip/dhcp-server/lease/print count-only where mac-address=%s and dynamic=no", mac)
	ap.runRouterCommand("192.168.1.88", checkCmd) // Just for logging

	// Create the reservation
	sshCmd := fmt.Sprintf("/ip/dhcp-server/lease/add address=%s mac-address=%s server=%s comment=%s",
		ip, mac, server, comment)

	return ap.runRouterCommand("192.168.1.88", sshCmd)
}

func (ap *AutoProvisioner) createDNSRecord(name, recordType, value string) error {
	// Use SSH to run pdnsutil on DNS server
	cmd := fmt.Sprintf("pdnsutil add-record %s %s %s %s",
		getDomainFromFQDN(name), getHostFromFQDN(name), recordType, value)

	return ap.runDNSCommand(cmd)
}

func (ap *AutoProvisioner) createReverseDNS(ip, name string) error {
	// Create PTR record
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return fmt.Errorf("invalid IP: %s", ip)
	}

	// Reverse the octets for PTR
	reverseZone := fmt.Sprintf("%s.%s.%s.in-addr.arpa", parts[2], parts[1], parts[0])
	cmd := fmt.Sprintf("pdnsutil add-record %s %s PTR %s.",
		reverseZone, parts[3], name)

	return ap.runDNSCommand(cmd)
}

func (ap *AutoProvisioner) runRouterCommand(host, cmd string) error {
	// This would use SSH - for now, we'll use the existing scanner's SSH infrastructure
	// In practice, this should be integrated with the scanner's SSH client pool
	log.Debugf("Router command: %s", cmd)

	// Execute via SSH
	sshCmd := fmt.Sprintf("ssh -o StrictHostKeyChecking=no -o ConnectTimeout=5 admin@%s '%s'", host, cmd)
	return runCommand(sshCmd)
}

func (ap *AutoProvisioner) runDNSCommand(cmd string) error {
	// Run pdnsutil on DNS server
	sshCmd := fmt.Sprintf("ssh -o StrictHostKeyChecking=no -o ConnectTimeout=5 root@%s '%s'",
		ap.dnsServer, cmd)
	return runCommand(sshCmd)
}

func runCommand(cmdStr string) error {
	log.Debugf("Executing: %s", cmdStr)

	cmd := exec.Command("sh", "-c", cmdStr)
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Debugf("Command failed: %v, output: %s", err, string(output))
		return fmt.Errorf("command failed: %v: %s", err, string(output))
	}
	log.Debugf("Command output: %s", string(output))
	return nil
}

func isLikelyPrimaryInterface(iface BaremetalInterface) bool {
	// Primary interface is typically eth0 or Intel NIC (ixgbe driver)
	// Secondary interface is typically eth1 or Mellanox NIC (mlx4_core, mlx5_core driver)

	// Check by driver - Intel is primary
	if strings.Contains(iface.Driver, "ixgbe") || strings.Contains(iface.Driver, "i40e") || strings.Contains(iface.Driver, "igb") {
		return true
	}

	// Mellanox is secondary
	if strings.Contains(iface.Driver, "mlx") {
		return false
	}

	// Fall back to interface name patterns
	primaryPatterns := []string{
		`^eth0$`,
		`^eno[0-9]+$`,
		`^enp[0-9]+s0$`,
		`^em[0-9]+$`,
	}

	for _, pattern := range primaryPatterns {
		if matched, _ := regexp.MatchString(pattern, iface.Name); matched {
			return true
		}
	}

	return false
}

func getDomainFromFQDN(fqdn string) string {
	parts := strings.SplitN(fqdn, ".", 2)
	if len(parts) == 2 {
		return parts[1]
	}
	return fqdn
}

func getHostFromFQDN(fqdn string) string {
	parts := strings.SplitN(fqdn, ".", 2)
	return parts[0]
}
