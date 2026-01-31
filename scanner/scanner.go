package scanner

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	log "github.com/sirupsen/logrus"
	"golang.org/x/crypto/ssh"

	"netman/config"
	"netman/models"
)

type routerConnection struct {
	config config.RouterConfig
	client *ssh.Client
	mu     sync.Mutex
}

type Scanner struct {
	cfg             *config.Config
	db              *models.DB
	routers         map[string]*routerConnection
	networks        map[string]bool // discovered networks
	netMu           sync.RWMutex
	switchScanner   *SwitchScanner
	autoProvisioner *AutoProvisioner
}

func New(cfg *config.Config, db *models.DB) *Scanner {
	s := &Scanner{
		cfg:      cfg,
		db:       db,
		routers:  make(map[string]*routerConnection),
		networks: make(map[string]bool),
	}

	// Initialize router connections
	for _, r := range cfg.Routers {
		s.routers[r.Name] = &routerConnection{config: r}
	}

	// Add static networks
	for _, cidr := range cfg.StaticNetworks {
		s.networks[cidr] = true
	}

	// Initialize switch scanner and auto-provisioner
	s.switchScanner = NewSwitchScanner(cfg, db)
	s.autoProvisioner = NewAutoProvisioner(db, cfg.DefaultDNSServer, s.switchScanner)

	return s
}

func (s *Scanner) Run(ctx context.Context) {
	// Start scan loops
	go s.dhcpScanLoop(ctx)
	go s.pingScanLoop(ctx)
	go s.dnsScanLoop(ctx)
	go s.switchScanLoop(ctx)
	go s.autoProvisionLoop(ctx)
}

func (s *Scanner) autoProvisionLoop(ctx context.Context) {
	// Wait for initial switch scan to complete
	time.Sleep(60 * time.Second)

	s.autoProvisioner.CheckForNewServers()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.autoProvisioner.CheckForNewServers()
		}
	}
}

func (s *Scanner) dhcpScanLoop(ctx context.Context) {
	s.scanAllRoutersDHCP()
	ticker := time.NewTicker(time.Duration(s.cfg.DHCPScanInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scanAllRoutersDHCP()
		}
	}
}

func (s *Scanner) pingScanLoop(ctx context.Context) {
	time.Sleep(10 * time.Second)
	s.scanPing()

	ticker := time.NewTicker(time.Duration(s.cfg.PingScanInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scanPing()
		}
	}
}

func (s *Scanner) dnsScanLoop(ctx context.Context) {
	time.Sleep(15 * time.Second)
	s.scanDNS()

	ticker := time.NewTicker(time.Duration(s.cfg.DNSCheckInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scanDNS()
		}
	}
}

func (s *Scanner) scanAllRoutersDHCP() {
	for name, rc := range s.routers {
		s.db.AddLog("info", "dhcp", fmt.Sprintf("Scanning router: %s (%s)", name, rc.config.Host))
		s.scanRouterDHCP(rc)
	}
}

func (s *Scanner) scanRouterDHCP(rc *routerConnection) {
	client, err := s.getSSHClient(rc)
	if err != nil {
		s.db.AddLog("error", "dhcp", fmt.Sprintf("SSH to %s failed: %v", rc.config.Host, err))
		return
	}

	// Try different commands for different router types
	commands := []struct {
		cmd    string
		parser func(string, string) []models.Host
	}{
		{"/ip/dhcp-server/lease/print detail without-paging", s.parseMikroTikLeases},
		{"cat /tmp/dhcp.leases", s.parseOpenWrtLeases},
		{"cat /var/lib/misc/dnsmasq.leases", s.parseDnsmasqLeases},
		{"ip neigh show", s.parseARPTable},
	}

	var hosts []models.Host
	for _, c := range commands {
		session, err := client.NewSession()
		if err != nil {
			continue
		}

		out, err := session.CombinedOutput(c.cmd)
		session.Close()
		if err == nil && len(out) > 0 {
			hosts = c.parser(string(out), rc.config.Name)
			if len(hosts) > 0 {
				s.db.AddLog("debug", "dhcp", fmt.Sprintf("Router %s: command '%s' returned %d hosts", rc.config.Name, c.cmd, len(hosts)))
				break
			}
		}
	}

	if len(hosts) == 0 {
		s.db.AddLog("warning", "dhcp", fmt.Sprintf("No DHCP data from router %s", rc.config.Name))
		return
	}

	s.db.AddLog("info", "dhcp", fmt.Sprintf("Router %s: found %d DHCP entries", rc.config.Name, len(hosts)))

	// Auto-discover networks from hosts
	for _, h := range hosts {
		if h.Network != "" {
			s.addDiscoveredNetwork(h.Network, rc.config.Name)
		}
	}

	// Save hosts
	for _, h := range hosts {
		h.HasDHCPReservation = true
		h.Source = "dhcp:" + rc.config.Name
		now := time.Now()
		h.LastSeen = &now

		id, isNew, err := s.db.UpsertHost(&h)
		if err != nil {
			s.db.AddLog("error", "dhcp", fmt.Sprintf("Failed to save host %s: %v", h.IPAddress, err))
			continue
		}

		if isNew {
			s.db.AddActivity(&models.Activity{
				EventType: "new_host",
				HostID:    &id,
				IPAddress: h.IPAddress,
				Network:   h.Network,
				Message:   fmt.Sprintf("New host discovered: %s (%s) via %s", h.IPAddress, h.Hostname, rc.config.Name),
			})
			log.Infof("New host: %s (%s) on %s", h.IPAddress, h.Hostname, h.Network)
		}
	}
}

func (s *Scanner) addDiscoveredNetwork(cidr, routerName string) {
	s.netMu.Lock()
	defer s.netMu.Unlock()

	if s.networks[cidr] {
		return
	}

	s.networks[cidr] = true

	// Add to database
	net := &models.Network{
		CIDR:        cidr,
		Name:        cidr,
		Description: fmt.Sprintf("Auto-discovered from %s", routerName),
		IsActive:    true,
	}
	s.db.UpsertNetwork(net)

	s.db.AddActivity(&models.Activity{
		EventType: "new_network",
		Network:   cidr,
		Message:   fmt.Sprintf("New network discovered: %s (via %s)", cidr, routerName),
	})
	log.Infof("New network discovered: %s", cidr)
}

func (s *Scanner) parseMikroTikLeases(output, routerName string) []models.Host {
	var hosts []models.Host

	// MikroTik format:
	//  0   address=192.168.1.100 mac-address=AA:BB:CC:DD:EE:FF ... host-name="myhost" ...
	// Normalize line endings and split by blank lines
	output = strings.ReplaceAll(output, "\r\n", "\n")
	output = strings.ReplaceAll(output, "\r", "\n")
	entries := regexp.MustCompile(`\n\s*\n`).Split(output, -1)
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		h := models.Host{FirstSeen: time.Now()}

		// Parse address
		if m := regexp.MustCompile(`address=(\d+\.\d+\.\d+\.\d+)`).FindStringSubmatch(entry); len(m) > 1 {
			h.IPAddress = m[1]
		}

		// Parse MAC
		if m := regexp.MustCompile(`mac-address=([0-9A-Fa-f:]+)`).FindStringSubmatch(entry); len(m) > 1 {
			h.MACAddress = strings.ToLower(m[1])
		}

		// Parse hostname
		if m := regexp.MustCompile(`host-name="([^"]+)"`).FindStringSubmatch(entry); len(m) > 1 {
			h.Hostname = m[1]
		}

		if h.IPAddress != "" {
			h.Network = s.detectNetworkCIDR(h.IPAddress)
			hosts = append(hosts, h)
		}
	}

	return hosts
}

func (s *Scanner) parseOpenWrtLeases(output, routerName string) []models.Host {
	return s.parseDnsmasqLeases(output, routerName)
}

func (s *Scanner) parseDnsmasqLeases(output, routerName string) []models.Host {
	var hosts []models.Host

	// Format: timestamp mac ip hostname clientid
	leaseRe := regexp.MustCompile(`(\d+)\s+([0-9a-fA-F:]{17})\s+(\d+\.\d+\.\d+\.\d+)\s+(\S+)`)

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()
		if matches := leaseRe.FindStringSubmatch(line); len(matches) >= 5 {
			hostname := matches[4]
			if hostname == "*" {
				hostname = ""
			}

			ip := matches[3]
			hosts = append(hosts, models.Host{
				IPAddress:  ip,
				MACAddress: strings.ToLower(matches[2]),
				Hostname:   hostname,
				Network:    s.detectNetworkCIDR(ip),
				FirstSeen:  time.Now(),
			})
		}
	}

	return hosts
}

func (s *Scanner) parseARPTable(output, routerName string) []models.Host {
	var hosts []models.Host

	// Format: ip dev ethX lladdr mac STATE
	arpRe := regexp.MustCompile(`(\d+\.\d+\.\d+\.\d+)\s+.*lladdr\s+([0-9a-fA-F:]{17})`)

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()
		if matches := arpRe.FindStringSubmatch(line); len(matches) >= 3 {
			ip := matches[1]
			hosts = append(hosts, models.Host{
				IPAddress:  ip,
				MACAddress: strings.ToLower(matches[2]),
				Network:    s.detectNetworkCIDR(ip),
				FirstSeen:  time.Now(),
			})
		}
	}

	return hosts
}

// detectNetworkCIDR determines the /24 network for an IP address
func (s *Scanner) detectNetworkCIDR(ip string) string {
	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return ""
	}

	// Check existing networks first
	s.netMu.RLock()
	for cidr := range s.networks {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			continue
		}
		if network.Contains(parsedIP) {
			s.netMu.RUnlock()
			return cidr
		}
	}
	s.netMu.RUnlock()

	// Default to /24 network
	ipv4 := parsedIP.To4()
	if ipv4 == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.0/24", ipv4[0], ipv4[1], ipv4[2])
}

func (s *Scanner) scanPing() {
	s.db.AddLog("info", "ping", "Starting ping scan")

	hosts, err := s.db.GetHosts("")
	if err != nil {
		s.db.AddLog("error", "ping", fmt.Sprintf("Failed to get hosts: %v", err))
		return
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 50)

	for _, h := range hosts {
		wg.Add(1)
		go func(host models.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			online := s.pingHost(host.IPAddress)
			now := time.Now()

			wasOnline := host.IsOnline
			var lastSeen *time.Time
			if online {
				lastSeen = &now
			} else {
				lastSeen = host.LastSeen
			}

			s.db.UpdateHostStatus(host.IPAddress, host.Network, online, lastSeen)

			if online && !wasOnline {
				s.db.AddActivity(&models.Activity{
					EventType: "host_online",
					HostID:    &host.ID,
					IPAddress: host.IPAddress,
					Network:   host.Network,
					Message:   fmt.Sprintf("Host came online: %s", host.IPAddress),
				})
			} else if !online && wasOnline {
				s.db.AddActivity(&models.Activity{
					EventType: "host_offline",
					HostID:    &host.ID,
					IPAddress: host.IPAddress,
					Network:   host.Network,
					Message:   fmt.Sprintf("Host went offline: %s", host.IPAddress),
				})
			}
		}(h)
	}

	wg.Wait()
	s.db.AddLog("info", "ping", fmt.Sprintf("Ping scan complete, checked %d hosts", len(hosts)))
}

func (s *Scanner) pingHost(ip string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ping", "-c", "1", "-W", "1", ip)
	err := cmd.Run()
	return err == nil
}

func (s *Scanner) scanDNS() {
	s.db.AddLog("info", "dns", "Starting DNS check")

	hosts, err := s.db.GetHosts("")
	if err != nil {
		s.db.AddLog("error", "dns", fmt.Sprintf("Failed to get hosts: %v", err))
		return
	}

	// Group hosts by their router's DNS server
	dnsServers := make(map[string]string) // network -> dns server
	for _, rc := range s.routers {
		// Associate networks with their router's DNS server
		for cidr := range s.networks {
			if _, exists := dnsServers[cidr]; !exists {
				dnsServers[cidr] = rc.config.DNSServer
			}
		}
	}

	client := &dns.Client{Timeout: 5 * time.Second}

	for _, h := range hosts {
		dnsServer := s.cfg.DefaultDNSServer
		if ds, ok := dnsServers[h.Network]; ok {
			dnsServer = ds
		}
		dnsServer = dnsServer + ":53"

		hasDNS := false
		dnsName := ""

		// Try reverse lookup
		arpa, err := dns.ReverseAddr(h.IPAddress)
		if err == nil {
			msg := new(dns.Msg)
			msg.SetQuestion(arpa, dns.TypePTR)

			resp, _, err := client.Exchange(msg, dnsServer)
			if err == nil && len(resp.Answer) > 0 {
				if ptr, ok := resp.Answer[0].(*dns.PTR); ok {
					hasDNS = true
					dnsName = strings.TrimSuffix(ptr.Ptr, ".")
				}
			}
		}

		// If we have a hostname, also check forward lookup
		if h.Hostname != "" && !hasDNS {
			msg := new(dns.Msg)
			msg.SetQuestion(dns.Fqdn(h.Hostname), dns.TypeA)

			resp, _, err := client.Exchange(msg, dnsServer)
			if err == nil && len(resp.Answer) > 0 {
				for _, ans := range resp.Answer {
					if a, ok := ans.(*dns.A); ok {
						if a.A.String() == h.IPAddress {
							hasDNS = true
							dnsName = h.Hostname
							break
						}
					}
				}
			}
		}

		wasHasDNS := h.HasDNSEntry
		if hasDNS != wasHasDNS || dnsName != h.DNSName {
			host := h
			host.HasDNSEntry = hasDNS
			host.DNSName = dnsName
			s.db.UpsertHost(&host)

			if hasDNS && !wasHasDNS {
				s.db.AddActivity(&models.Activity{
					EventType: "dns_found",
					HostID:    &h.ID,
					IPAddress: h.IPAddress,
					Network:   h.Network,
					Message:   fmt.Sprintf("DNS entry found for %s: %s", h.IPAddress, dnsName),
				})
			}
		}
	}

	s.db.AddLog("info", "dns", "DNS check complete")
}

func (s *Scanner) getSSHClient(rc *routerConnection) (*ssh.Client, error) {
	rc.mu.Lock()
	defer rc.mu.Unlock()

	if rc.client != nil {
		_, _, err := rc.client.SendRequest("keepalive@openssh.com", true, nil)
		if err == nil {
			return rc.client, nil
		}
		rc.client.Close()
		rc.client = nil
	}

	key, err := loadPrivateKey(rc.config.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load SSH key: %v", err)
	}

	config := &ssh.ClientConfig{
		User: rc.config.User,
		Auth: []ssh.AuthMethod{
			ssh.PublicKeys(key),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}

	client, err := ssh.Dial("tcp", rc.config.Host+":22", config)
	if err != nil {
		return nil, err
	}

	rc.client = client
	return client, nil
}

func loadPrivateKey(path string) (ssh.Signer, error) {
	key, err := exec.Command("cat", path).Output()
	if err != nil {
		return nil, err
	}

	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, err
	}

	return signer, nil
}

// Manual scan triggers
func (s *Scanner) TriggerDHCPScan() {
	go s.scanAllRoutersDHCP()
}

func (s *Scanner) TriggerPingScan() {
	go s.scanPing()
}

func (s *Scanner) TriggerDNSScan() {
	go s.scanDNS()
}

// GetNetworks returns discovered networks
func (s *Scanner) GetNetworks() []string {
	s.netMu.RLock()
	defer s.netMu.RUnlock()

	networks := make([]string, 0, len(s.networks))
	for cidr := range s.networks {
		networks = append(networks, cidr)
	}
	return networks
}

// GetDNSServer returns the configured DNS server
func (s *Scanner) GetDNSServer() string {
	return s.cfg.DefaultDNSServer
}

// TriggerAutoProvision triggers a manual check for new servers
func (s *Scanner) TriggerAutoProvision() {
	go s.autoProvisioner.CheckForNewServers()
}
