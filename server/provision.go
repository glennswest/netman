package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"netman/models"
)

// Container reservation request/response
type ContainerIPRequest struct {
	Name    string `json:"name"`    // e.g., "network.g10.lo"
	Network string `json:"network"` // e.g., "192.168.10.0/24" or "g10"
	MAC     string `json:"mac,omitempty"`
}

type ContainerIPResponse struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Network string `json:"network"`
	IsNew   bool   `json:"is_new"`
}

// DNS request/response
type DNSRequest struct {
	Name    string `json:"name"`    // e.g., "server1.g10.lo"
	Type    string `json:"type"`    // A, PTR, CNAME
	Value   string `json:"value"`   // IP for A, hostname for PTR/CNAME
	Reverse bool   `json:"reverse"` // auto-create reverse PTR
}

// DHCP reservation request
type DHCPRequest struct {
	IP      string `json:"ip"`
	MAC     string `json:"mac"`
	Name    string `json:"name"`    // comment/hostname
	Network string `json:"network"` // which network/server
}

// handleContainerIP handles container IP reservation requests
// POST /api/provision/container - request or get existing IP for a container
func (s *Server) handleContainerIP(w http.ResponseWriter, r *http.Request) {
	var req ContainerIPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	// Determine network from name or request
	network := req.Network
	if network == "" {
		network = s.inferNetworkFromName(req.Name)
	}

	// Check if container already has a reservation
	existing, err := s.db.GetContainerReservation(req.Name)
	if err == nil && existing != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ContainerIPResponse{
			Name:    req.Name,
			IP:      existing.IP,
			Network: existing.Network,
			IsNew:   false,
		})
		return
	}

	// Allocate new IP (200+ range for containers)
	newIP, err := s.allocateContainerIP(network)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to allocate IP: %v", err), http.StatusInternalServerError)
		return
	}

	// Save reservation
	res := &models.ContainerReservation{
		Name:    req.Name,
		IP:      newIP,
		Network: network,
		MAC:     req.MAC,
	}
	if err := s.db.SaveContainerReservation(res); err != nil {
		http.Error(w, fmt.Sprintf("Failed to save reservation: %v", err), http.StatusInternalServerError)
		return
	}

	// Create DNS entries
	s.createDNSForContainer(req.Name, newIP)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ContainerIPResponse{
		Name:    req.Name,
		IP:      newIP,
		Network: network,
		IsNew:   true,
	})
}

// handleDNSAdd adds a DNS record
// POST /api/provision/dns
func (s *Server) handleDNSAdd(w http.ResponseWriter, r *http.Request) {
	var req DNSRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.Value == "" {
		http.Error(w, "Name and value are required", http.StatusBadRequest)
		return
	}

	if req.Type == "" {
		req.Type = "A"
	}

	dnsServer := s.scanner.GetDNSServer()

	// Add forward record
	zone := extractZone(req.Name)
	record := strings.TrimSuffix(req.Name, "."+zone)

	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("root@%s", dnsServer),
		fmt.Sprintf("pdnsutil add-record %s %s %s %s", zone, record, req.Type, req.Value))
	output, err := cmd.CombinedOutput()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to add DNS record: %s", string(output)), http.StatusInternalServerError)
		return
	}

	// Add reverse PTR if requested and type is A
	if req.Reverse && req.Type == "A" {
		s.createReverseDNS(req.Value, req.Name, dnsServer)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"message": fmt.Sprintf("Added %s record for %s", req.Type, req.Name),
	})
}

// handleDNSDelete removes a DNS record
// DELETE /api/provision/dns
func (s *Server) handleDNSDelete(w http.ResponseWriter, r *http.Request) {
	var req DNSRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	if req.Type == "" {
		req.Type = "A"
	}

	dnsServer := s.scanner.GetDNSServer()
	zone := extractZone(req.Name)

	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("root@%s", dnsServer),
		fmt.Sprintf("pdnsutil delete-rrset %s %s %s", zone, req.Name, req.Type))
	output, err := cmd.CombinedOutput()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to delete DNS record: %s", string(output)), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"message": fmt.Sprintf("Deleted %s record for %s", req.Type, req.Name),
	})
}

// handleDHCPAdd adds a DHCP reservation
// POST /api/provision/dhcp
func (s *Server) handleDHCPAdd(w http.ResponseWriter, r *http.Request) {
	var req DHCPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.IP == "" || req.MAC == "" {
		http.Error(w, "IP and MAC are required", http.StatusBadRequest)
		return
	}

	// Determine which router handles this network
	router, server := s.getDHCPServerForIP(req.IP)
	if router == "" {
		http.Error(w, "Could not determine DHCP server for this IP", http.StatusBadRequest)
		return
	}

	comment := req.Name
	if comment == "" {
		comment = "netman-reservation"
	}

	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("admin@%s", router),
		fmt.Sprintf("/ip/dhcp-server/lease/add address=%s mac-address=%s server=%s comment=\"%s\"",
			req.IP, req.MAC, server, comment))
	output, err := cmd.CombinedOutput()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to add DHCP reservation: %s", string(output)), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"message": fmt.Sprintf("Added DHCP reservation for %s -> %s", req.MAC, req.IP),
	})
}

// handleDHCPDelete removes a DHCP reservation
// DELETE /api/provision/dhcp
func (s *Server) handleDHCPDelete(w http.ResponseWriter, r *http.Request) {
	var req DHCPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.IP == "" && req.MAC == "" {
		http.Error(w, "IP or MAC is required", http.StatusBadRequest)
		return
	}

	router, _ := s.getDHCPServerForIP(req.IP)
	if router == "" {
		// Try main router as fallback
		router = "192.168.1.1"
	}

	var findExpr string
	if req.IP != "" {
		findExpr = fmt.Sprintf("address=%s", req.IP)
	} else {
		findExpr = fmt.Sprintf("mac-address=%s", req.MAC)
	}

	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("admin@%s", router),
		fmt.Sprintf("/ip/dhcp-server/lease/remove [find %s]", findExpr))
	output, err := cmd.CombinedOutput()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to remove DHCP reservation: %s", string(output)), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"message": "Removed DHCP reservation",
	})
}

// Helper functions

func (s *Server) inferNetworkFromName(name string) string {
	// Parse network from domain: network.g10.lo -> 192.168.10.0/24
	if strings.Contains(name, ".g10.") || strings.HasSuffix(name, ".g10.lo") {
		return "192.168.10.0/24"
	}
	if strings.Contains(name, ".g11.") || strings.HasSuffix(name, ".g11.lo") {
		return "192.168.11.0/24"
	}
	if strings.Contains(name, ".gw.") || strings.HasSuffix(name, ".gw.lo") {
		return "192.168.1.0/24"
	}
	if strings.Contains(name, ".bm.") || strings.HasSuffix(name, ".bm.lo") {
		return "10.19.33.0/24"
	}
	return "192.168.10.0/24" // default to g10
}

func (s *Server) allocateContainerIP(network string) (string, error) {
	// Get network prefix (e.g., "192.168.10" from "192.168.10.0/24")
	prefix := strings.TrimSuffix(network, ".0/24")
	if strings.Contains(prefix, "/") {
		parts := strings.Split(prefix, "/")
		prefix = strings.TrimSuffix(parts[0], ".0")
	}

	// Get existing reservations for this network
	reservations, err := s.db.GetContainerReservationsForNetwork(network)
	if err != nil {
		return "", err
	}

	// Find used IPs in 200-254 range
	usedIPs := make(map[int]bool)
	for _, r := range reservations {
		parts := strings.Split(r.IP, ".")
		if len(parts) == 4 {
			if lastOctet, err := strconv.Atoi(parts[3]); err == nil {
				usedIPs[lastOctet] = true
			}
		}
	}

	// Allocate from 200-254
	for i := 200; i <= 254; i++ {
		if !usedIPs[i] {
			return fmt.Sprintf("%s.%d", prefix, i), nil
		}
	}

	return "", fmt.Errorf("no available IPs in container range (200-254)")
}

func (s *Server) createDNSForContainer(name, ip string) {
	dnsServer := s.scanner.GetDNSServer()

	// Extract zone and record name
	zone := extractZone(name)
	record := strings.TrimSuffix(name, "."+zone)

	// Add A record
	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("root@%s", dnsServer),
		fmt.Sprintf("pdnsutil add-record %s %s A %s", zone, record, ip))
	cmd.Run()

	// Add reverse PTR
	s.createReverseDNS(ip, name, dnsServer)
}

func (s *Server) createReverseDNS(ip, hostname, dnsServer string) {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return
	}

	reverseZone := fmt.Sprintf("%s.%s.%s.in-addr.arpa", parts[2], parts[1], parts[0])
	ptrRecord := parts[3]

	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=accept-new", fmt.Sprintf("root@%s", dnsServer),
		fmt.Sprintf("pdnsutil add-record %s %s PTR %s", reverseZone, ptrRecord, hostname))
	cmd.Run()
}

func extractZone(fqdn string) string {
	// Extract zone from FQDN: server1.g10.lo -> g10.lo
	parts := strings.Split(fqdn, ".")
	if len(parts) >= 2 {
		return strings.Join(parts[len(parts)-2:], ".")
	}
	return fqdn
}

func (s *Server) getDHCPServerForIP(ip string) (router string, server string) {
	// Map IP ranges to their DHCP servers
	if strings.HasPrefix(ip, "192.168.1.") {
		return "192.168.1.1", "defconf"
	}
	if strings.HasPrefix(ip, "192.168.10.") {
		return "192.168.1.88", "dhcp10"
	}
	if strings.HasPrefix(ip, "192.168.11.") {
		return "192.168.1.88", "dhcp11"
	}
	if strings.HasPrefix(ip, "10.19.33.") {
		return "192.168.1.1", "baremetaldhcpserver"
	}
	return "", ""
}

// Validate MAC address format
func isValidMAC(mac string) bool {
	macRegex := regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
	return macRegex.MatchString(mac)
}
