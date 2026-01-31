package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// API Handlers

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"version": s.version})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.db.GetStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request) {
	network := r.URL.Query().Get("network")
	hosts, err := s.db.GetHosts(network)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(hosts)
}

func (s *Server) handleGetHost(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id, err := strconv.ParseInt(vars["id"], 10, 64)
	if err != nil {
		http.Error(w, "Invalid host ID", http.StatusBadRequest)
		return
	}

	host, err := s.db.GetHost(id)
	if err != nil {
		http.Error(w, "Host not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(host)
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id, err := strconv.ParseInt(vars["id"], 10, 64)
	if err != nil {
		http.Error(w, "Invalid host ID", http.StatusBadRequest)
		return
	}

	if err := s.db.DeleteHost(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"Host deleted"}`))
}

func (s *Server) handleListNetworks(w http.ResponseWriter, r *http.Request) {
	networks, err := s.db.GetNetworks()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(networks)
}

func (s *Server) handleGetNetwork(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	cidr, _ := url.PathUnescape(vars["cidr"])

	network, err := s.db.GetNetwork(cidr)
	if err != nil {
		http.Error(w, "Network not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(network)
}

func (s *Server) handleListActivities(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	activities, err := s.db.GetActivities(limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(activities)
}

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	limit := 500
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	level := r.URL.Query().Get("level")

	logs, err := s.db.GetLogs(limit, level)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(logs)
}

func (s *Server) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	if err := s.db.ClearLogs(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleTriggerDHCPScan(w http.ResponseWriter, r *http.Request) {
	s.scanner.TriggerDHCPScan()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"DHCP scan triggered"}`))
}

func (s *Server) handleTriggerPingScan(w http.ResponseWriter, r *http.Request) {
	s.scanner.TriggerPingScan()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"Ping scan triggered"}`))
}

func (s *Server) handleTriggerDNSScan(w http.ResponseWriter, r *http.Request) {
	s.scanner.TriggerDNSScan()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"DNS scan triggered"}`))
}

func (s *Server) handleTriggerSwitchScan(w http.ResponseWriter, r *http.Request) {
	s.scanner.TriggerSwitchScan()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"Switch scan triggered"}`))
}

func (s *Server) handleTriggerAutoProvision(w http.ResponseWriter, r *http.Request) {
	s.scanner.TriggerAutoProvision()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"Auto-provision check triggered"}`))
}

func (s *Server) handleListSwitches(w http.ResponseWriter, r *http.Request) {
	switches, err := s.db.GetSwitches()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(switches)
}

func (s *Server) handleGetSwitchPorts(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	name := vars["name"]

	ports, err := s.scanner.GetSwitchPorts(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ports)
}

// HTMX HTML Fragment Handlers

func (s *Server) handleStatsHTML(w http.ResponseWriter, r *http.Request) {
	stats, err := s.db.GetStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<div class="row g-3">
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card primary">
			<div class="stat-value">%d</div>
			<div class="stat-label">Total Hosts</div>
		</div>
	</div>
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card success">
			<div class="stat-value">%d</div>
			<div class="stat-label">Online</div>
		</div>
	</div>
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card">
			<div class="stat-value">%d</div>
			<div class="stat-label">Offline</div>
		</div>
	</div>
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card purple">
			<div class="stat-value">%d</div>
			<div class="stat-label">With DNS</div>
		</div>
	</div>
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card warning">
			<div class="stat-value">%d</div>
			<div class="stat-label">DHCP</div>
		</div>
	</div>
	<div class="col-6 col-md-4 col-lg-2">
		<div class="stat-card">
			<div class="stat-value">%d</div>
			<div class="stat-label">Networks</div>
		</div>
	</div>
</div>`, stats.TotalHosts, stats.OnlineHosts, stats.OfflineHosts, stats.WithDNS, stats.WithDHCP, stats.Networks)
}

func (s *Server) handleHostsHTML(w http.ResponseWriter, r *http.Request) {
	network := r.URL.Query().Get("network")
	hosts, err := s.db.GetHosts(network)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(hosts) == 0 {
		fmt.Fprint(w, `<tr><td colspan="9" class="text-center py-5 text-muted">No hosts found</td></tr>`)
		return
	}

	for _, h := range hosts {
		statusClass := "offline"
		if h.IsOnline {
			statusClass = "online"
		}

		dnsIcon := `<span class="x-icon"><i class="bi bi-x"></i></span>`
		if h.HasDNSEntry {
			dnsIcon = `<span class="check-icon"><i class="bi bi-check-lg"></i></span>`
		}

		dhcpIcon := `<span class="x-icon"><i class="bi bi-x"></i></span>`
		if h.HasDHCPReservation {
			dhcpIcon = `<span class="check-icon"><i class="bi bi-check-lg"></i></span>`
		}

		lastSeen := "-"
		if h.LastSeen != nil {
			lastSeen = formatTimeAgo(*h.LastSeen)
		}

		hostname := html.EscapeString(h.Hostname)
		if hostname == "" {
			hostname = `<span class="text-muted">-</span>`
		}

		dnsName := html.EscapeString(h.DNSName)
		if dnsName == "" {
			dnsName = `<span class="text-muted">-</span>`
		}

		mac := html.EscapeString(h.MACAddress)
		if mac == "" {
			mac = `<span class="text-muted">-</span>`
		}

		switchPort := `<span class="text-muted">-</span>`
		if h.SwitchName != "" && h.SwitchPort != "" {
			switchPort = fmt.Sprintf(`<span class="badge bg-secondary">%s</span> <small class="text-muted">%s</small>`,
				html.EscapeString(h.SwitchName), html.EscapeString(h.SwitchPort))
		}

		fmt.Fprintf(w, `<tr>
	<td><span class="status-dot %s"></span></td>
	<td><code>%s</code></td>
	<td>%s</td>
	<td>%s</td>
	<td><code class="text-muted">%s</code></td>
	<td>%s</td>
	<td class="text-center">%s</td>
	<td class="text-center">%s</td>
	<td><span class="text-muted">%s</span></td>
</tr>`, statusClass, h.IPAddress, hostname, dnsName, mac, switchPort, dnsIcon, dhcpIcon, lastSeen)
	}
}

func (s *Server) handleHostDetailHTML(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id, err := strconv.ParseInt(vars["id"], 10, 64)
	if err != nil {
		http.Error(w, "Invalid host ID", http.StatusBadRequest)
		return
	}

	host, err := s.db.GetHost(id)
	if err != nil {
		http.Error(w, "Host not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	statusClass := "danger"
	statusText := "Offline"
	if host.IsOnline {
		statusClass = "success"
		statusText = "Online"
	}

	fmt.Fprintf(w, `
<div class="card">
	<div class="card-header d-flex justify-content-between align-items-center">
		<h5 class="mb-0">Host Details</h5>
		<span class="badge bg-%s">%s</span>
	</div>
	<div class="card-body">
		<dl class="row mb-0">
			<dt class="col-sm-4">IP Address</dt>
			<dd class="col-sm-8"><code>%s</code></dd>
			<dt class="col-sm-4">Hostname</dt>
			<dd class="col-sm-8">%s</dd>
			<dt class="col-sm-4">DNS Name</dt>
			<dd class="col-sm-8">%s</dd>
			<dt class="col-sm-4">MAC Address</dt>
			<dd class="col-sm-8"><code>%s</code></dd>
			<dt class="col-sm-4">Network</dt>
			<dd class="col-sm-8">%s</dd>
			<dt class="col-sm-4">Switch / Port</dt>
			<dd class="col-sm-8">%s / %s</dd>
			<dt class="col-sm-4">First Seen</dt>
			<dd class="col-sm-8">%s</dd>
			<dt class="col-sm-4">Last Seen</dt>
			<dd class="col-sm-8">%s</dd>
		</dl>
	</div>
</div>`,
		statusClass, statusText,
		host.IPAddress,
		html.EscapeString(orDefault(host.Hostname, "-")),
		html.EscapeString(orDefault(host.DNSName, "-")),
		html.EscapeString(orDefault(host.MACAddress, "-")),
		host.Network,
		html.EscapeString(orDefault(host.SwitchName, "-")),
		html.EscapeString(orDefault(host.SwitchPort, "-")),
		host.FirstSeen.Format("2006-01-02 15:04:05"),
		formatTimePtr(host.LastSeen))
}

func (s *Server) handleNetworksHTML(w http.ResponseWriter, r *http.Request) {
	networks, err := s.db.GetNetworks()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(networks) == 0 {
		fmt.Fprint(w, `<div class="text-center py-5 text-muted">No networks discovered yet</div>`)
		return
	}

	fmt.Fprint(w, `<div class="row g-3">`)
	for _, n := range networks {
		name := n.Name
		if name == "" {
			name = n.CIDR
		}

		onlinePercent := 0
		if n.HostCount > 0 {
			onlinePercent = (n.OnlineCount * 100) / n.HostCount
		}

		escapedCIDR := url.QueryEscape(n.CIDR)

		fmt.Fprintf(w, `
<div class="col-md-6 col-lg-4">
	<div class="network-card" hx-get="/htmx/networks/hosts?cidr=%s" hx-target="#networks-content" hx-swap="innerHTML">
		<div class="network-name">%s</div>
		<div class="network-cidr">%s</div>
		<div class="network-stats">
			<span><strong class="text-primary">%d</strong> hosts</span>
			<span><strong class="text-success">%d</strong> online (%d%%)</span>
		</div>
	</div>
</div>`, escapedCIDR, html.EscapeString(name), n.CIDR, n.HostCount, n.OnlineCount, onlinePercent)
	}
	fmt.Fprint(w, `</div>`)
}

func (s *Server) handleNetworksSummaryHTML(w http.ResponseWriter, r *http.Request) {
	networks, err := s.db.GetNetworks()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(networks) == 0 {
		fmt.Fprint(w, `<div class="text-muted text-center py-3">No networks</div>`)
		return
	}

	for _, n := range networks {
		name := n.Name
		if name == "" {
			name = n.CIDR
		}

		fmt.Fprintf(w, `
<div class="d-flex justify-content-between align-items-center py-2 border-bottom">
	<div>
		<div class="fw-medium">%s</div>
		<small class="text-muted">%s</small>
	</div>
	<div class="text-end">
		<span class="text-success fw-bold">%d</span>
		<span class="text-muted">/</span>
		<span>%d</span>
	</div>
</div>`, html.EscapeString(name), n.CIDR, n.OnlineCount, n.HostCount)
	}
}

func (s *Server) handleNetworkHostsHTML(w http.ResponseWriter, r *http.Request) {
	cidr := r.URL.Query().Get("cidr")

	network, err := s.db.GetNetwork(cidr)
	if err != nil {
		http.Error(w, "Network not found", http.StatusNotFound)
		return
	}

	hosts, err := s.db.GetHosts(cidr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	name := network.Name
	if name == "" {
		name = network.CIDR
	}

	fmt.Fprintf(w, `
<div class="d-flex justify-content-between align-items-center mb-3">
	<div>
		<h4 class="mb-0">%s</h4>
		<span class="text-muted">%s</span>
	</div>
	<button class="btn btn-outline-secondary" hx-get="/htmx/networks" hx-target="#networks-content" hx-swap="innerHTML">
		<i class="bi bi-arrow-left me-1"></i>Back
	</button>
</div>
<div class="card">
	<div class="table-responsive">
		<table class="table table-hover mb-0">
			<thead>
				<tr>
					<th width="50">Status</th>
					<th>IP Address</th>
					<th>Hostname</th>
					<th>DNS Name</th>
					<th>MAC Address</th>
					<th>Switch / Port</th>
					<th width="60" class="text-center">DNS</th>
					<th width="60" class="text-center">DHCP</th>
					<th>Last Seen</th>
				</tr>
			</thead>
			<tbody>`, html.EscapeString(name), network.CIDR)

	if len(hosts) == 0 {
		fmt.Fprint(w, `<tr><td colspan="9" class="text-center py-5 text-muted">No hosts in this network</td></tr>`)
	} else {
		for _, h := range hosts {
			statusClass := "offline"
			if h.IsOnline {
				statusClass = "online"
			}

			dnsIcon := `<span class="x-icon"><i class="bi bi-x"></i></span>`
			if h.HasDNSEntry {
				dnsIcon = `<span class="check-icon"><i class="bi bi-check-lg"></i></span>`
			}

			dhcpIcon := `<span class="x-icon"><i class="bi bi-x"></i></span>`
			if h.HasDHCPReservation {
				dhcpIcon = `<span class="check-icon"><i class="bi bi-check-lg"></i></span>`
			}

			lastSeen := "-"
			if h.LastSeen != nil {
				lastSeen = formatTimeAgo(*h.LastSeen)
			}

			hostname := html.EscapeString(h.Hostname)
			if hostname == "" {
				hostname = `<span class="text-muted">-</span>`
			}

			dnsName := html.EscapeString(h.DNSName)
			if dnsName == "" {
				dnsName = `<span class="text-muted">-</span>`
			}

			mac := html.EscapeString(h.MACAddress)
			if mac == "" {
				mac = `<span class="text-muted">-</span>`
			}

			switchPort := `<span class="text-muted">-</span>`
			if h.SwitchName != "" && h.SwitchPort != "" {
				switchPort = fmt.Sprintf(`<span class="badge bg-secondary">%s</span> <small class="text-muted">%s</small>`,
					html.EscapeString(h.SwitchName), html.EscapeString(h.SwitchPort))
			}

			fmt.Fprintf(w, `<tr>
	<td><span class="status-dot %s"></span></td>
	<td><code>%s</code></td>
	<td>%s</td>
	<td>%s</td>
	<td><code class="text-muted">%s</code></td>
	<td>%s</td>
	<td class="text-center">%s</td>
	<td class="text-center">%s</td>
	<td><span class="text-muted">%s</span></td>
</tr>`, statusClass, h.IPAddress, hostname, dnsName, mac, switchPort, dnsIcon, dhcpIcon, lastSeen)
		}
	}

	fmt.Fprint(w, `</tbody></table></div></div>`)
}

func (s *Server) handleActivitiesHTML(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	activities, err := s.db.GetActivities(limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(activities) == 0 {
		fmt.Fprint(w, `<div class="text-center py-5 text-muted">No activity yet</div>`)
		return
	}

	for _, a := range activities {
		iconClass := "bi-info-circle"
		iconType := "dns"

		switch a.EventType {
		case "new_host":
			iconClass = "bi-plus-circle-fill"
			iconType = "new-host"
		case "host_online":
			iconClass = "bi-arrow-up-circle-fill"
			iconType = "online"
		case "host_offline":
			iconClass = "bi-arrow-down-circle-fill"
			iconType = "offline"
		case "dns_found":
			iconClass = "bi-globe"
			iconType = "dns"
		case "new_network":
			iconClass = "bi-diagram-3-fill"
			iconType = "network"
		}

		ipDisplay := ""
		if a.IPAddress != "" {
			ipDisplay = fmt.Sprintf(`<code class="ms-2">%s</code>`, a.IPAddress)
		}

		fmt.Fprintf(w, `
<div class="activity-item">
	<div class="activity-icon %s">
		<i class="bi %s"></i>
	</div>
	<div class="activity-content">
		<div class="activity-message">%s%s</div>
		<div class="activity-meta">%s</div>
	</div>
</div>`, iconType, iconClass, html.EscapeString(a.Message), ipDisplay, formatTimeAgo(a.Timestamp))
	}
}

func (s *Server) handleLogsHTML(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	level := r.URL.Query().Get("level")

	logs, err := s.db.GetLogs(limit, level)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(logs) == 0 {
		fmt.Fprint(w, `<div class="text-center py-5 text-muted">No logs</div>`)
		return
	}

	for _, l := range logs {
		timestamp := l.Timestamp.Format("15:04:05")
		fmt.Fprintf(w, `<div class="log-line">
	<span class="log-time">%s</span>
	<span class="log-level %s">%s</span>
	<span class="log-source">[%s]</span>
	<span class="log-message">%s</span>
</div>`, timestamp, l.Level, strings.ToUpper(l.Level), l.Source, html.EscapeString(l.Message))
	}
}

// Helper functions

func formatTimeAgo(t time.Time) string {
	d := time.Since(t)

	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		mins := int(d.Minutes())
		if mins == 1 {
			return "1 min ago"
		}
		return fmt.Sprintf("%d mins ago", mins)
	}
	if d < 24*time.Hour {
		hours := int(d.Hours())
		if hours == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", hours)
	}

	days := int(d.Hours() / 24)
	if days == 1 {
		return "1 day ago"
	}
	if days < 30 {
		return fmt.Sprintf("%d days ago", days)
	}

	return t.Format("Jan 2, 2006")
}

func formatTimePtr(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Format("2006-01-02 15:04:05")
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Switch display HTMX handlers

func (s *Server) handleSwitchesHTML(w http.ResponseWriter, r *http.Request) {
	switches, err := s.db.GetSwitches()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if len(switches) == 0 {
		fmt.Fprint(w, `<div class="text-center py-5 text-muted">No switches configured</div>`)
		return
	}

	fmt.Fprint(w, `<div class="row g-3">`)
	for _, sw := range switches {
		fmt.Fprintf(w, `
<div class="col-md-6 col-lg-4">
	<div class="card h-100">
		<div class="card-header d-flex justify-content-between align-items-center">
			<h6 class="mb-0">%s</h6>
			<small class="text-muted">%s</small>
		</div>
		<div class="card-body p-2">
			<div hx-get="/htmx/switches/%s/ports" hx-trigger="load" hx-swap="innerHTML">
				<div class="text-center py-3"><div class="spinner-border spinner-border-sm"></div></div>
			</div>
		</div>
	</div>
</div>`, html.EscapeString(sw.Name), sw.Host, html.EscapeString(sw.Name))
	}
	fmt.Fprint(w, `</div>`)
}

func (s *Server) handleSwitchPortsHTML(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	name := vars["name"]

	ports, err := s.scanner.GetSwitchPorts(name)
	if err != nil {
		fmt.Fprintf(w, `<div class="text-danger small">Error: %s</div>`, html.EscapeString(err.Error()))
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	fmt.Fprint(w, `<div class="switch-ports">`)
	for _, port := range ports {
		if port.Port == "lo" {
			continue
		}

		statusClass := "port-down"
		statusIcon := "bi-circle"
		if port.IsUp {
			statusClass = "port-up"
			statusIcon = "bi-circle-fill"
		}
		if port.IsUplink {
			statusClass += " port-uplink"
		}

		fmt.Fprintf(w, `<div class="port-row %s">`, statusClass)
		fmt.Fprintf(w, `<span class="port-name"><i class="bi %s me-1"></i>%s</span>`,
			statusIcon, html.EscapeString(port.Port))

		if port.IsUplink {
			fmt.Fprint(w, `<span class="badge bg-info ms-1">uplink</span>`)
		}

		if len(port.Hosts) > 0 {
			fmt.Fprint(w, `<div class="port-hosts">`)
			for _, host := range port.Hosts {
				hostClass := "host-offline"
				if host.IsOnline {
					hostClass = "host-online"
				}

				name := host.DNSName
				if name == "" {
					name = host.Hostname
				}
				if name == "" {
					name = host.IP
				}
				if name == "" {
					name = host.MAC
				}

				fmt.Fprintf(w, `<div class="port-host %s">`, hostClass)
				if host.IP != "" {
					fmt.Fprintf(w, `<code class="small">%s</code> `, host.IP)
				}
				if name != host.IP && name != "" {
					fmt.Fprintf(w, `<span class="small text-muted">%s</span>`, html.EscapeString(name))
				}
				fmt.Fprint(w, `</div>`)
			}
			fmt.Fprint(w, `</div>`)
		}

		fmt.Fprint(w, `</div>`)
	}
	fmt.Fprint(w, `</div>`)
}
