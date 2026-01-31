package models

import (
	"database/sql"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Host struct {
	ID                 int64      `json:"id"`
	IPAddress          string     `json:"ip_address"`
	MACAddress         string     `json:"mac_address,omitempty"`
	Hostname           string     `json:"hostname,omitempty"`
	DNSName            string     `json:"dns_name,omitempty"`
	Network            string     `json:"network"`
	IsOnline           bool       `json:"is_online"`
	HasDNSEntry        bool       `json:"has_dns_entry"`
	HasDHCPReservation bool       `json:"has_dhcp_reservation"`
	SwitchName         string     `json:"switch_name,omitempty"`
	SwitchPort         string     `json:"switch_port,omitempty"`
	FirstSeen          time.Time  `json:"first_seen"`
	LastSeen           *time.Time `json:"last_seen,omitempty"`
	LastChecked        *time.Time `json:"last_checked,omitempty"`
	Source             string     `json:"source"`
}

type Activity struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	EventType string    `json:"event_type"`
	HostID    *int64    `json:"host_id,omitempty"`
	IPAddress string    `json:"ip_address,omitempty"`
	Network   string    `json:"network,omitempty"`
	Message   string    `json:"message"`
	Details   string    `json:"details,omitempty"`
}

type Log struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Source    string    `json:"source"`
	Message   string    `json:"message"`
}

type Network struct {
	ID          int64      `json:"id"`
	CIDR        string     `json:"cidr"`
	Name        string     `json:"name,omitempty"`
	Description string     `json:"description,omitempty"`
	Gateway     string     `json:"gateway,omitempty"`
	DNSDomain   string     `json:"dns_domain,omitempty"`
	IsActive    bool       `json:"is_active"`
	LastScan    *time.Time `json:"last_scan,omitempty"`
	HostCount   int        `json:"host_count,omitempty"`
	OnlineCount int        `json:"online_count,omitempty"`
}

type Switch struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Community string `json:"community,omitempty"`
	Model     string `json:"model,omitempty"`
	PortCount int    `json:"port_count,omitempty"`
}

type ContainerReservation struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	IP        string    `json:"ip"`
	Network   string    `json:"network"`
	MAC       string    `json:"mac,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type DB struct {
	*sql.DB
}

func NewDB(path string) (*DB, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL")
	if err != nil {
		return nil, err
	}

	if err := initSchema(db); err != nil {
		return nil, err
	}

	return &DB{db}, nil
}

func initSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS hosts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ip_address TEXT NOT NULL,
		mac_address TEXT,
		hostname TEXT,
		dns_name TEXT,
		network TEXT NOT NULL,
		is_online INTEGER DEFAULT 0,
		has_dns_entry INTEGER DEFAULT 0,
		has_dhcp_reservation INTEGER DEFAULT 0,
		switch_name TEXT,
		switch_port TEXT,
		first_seen DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_seen DATETIME,
		last_checked DATETIME,
		source TEXT,
		UNIQUE(ip_address, network)
	);

	CREATE TABLE IF NOT EXISTS activities (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
		event_type TEXT NOT NULL,
		host_id INTEGER,
		ip_address TEXT,
		network TEXT,
		message TEXT,
		details TEXT,
		FOREIGN KEY (host_id) REFERENCES hosts(id)
	);

	CREATE TABLE IF NOT EXISTS logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
		level TEXT DEFAULT 'info',
		source TEXT,
		message TEXT
	);

	CREATE TABLE IF NOT EXISTS networks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cidr TEXT UNIQUE NOT NULL,
		name TEXT,
		description TEXT,
		gateway TEXT,
		dns_domain TEXT,
		is_active INTEGER DEFAULT 1,
		last_scan DATETIME
	);

	CREATE TABLE IF NOT EXISTS switches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		host TEXT NOT NULL,
		community TEXT,
		model TEXT,
		port_count INTEGER
	);

	CREATE TABLE IF NOT EXISTS container_reservations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		ip TEXT NOT NULL,
		network TEXT NOT NULL,
		mac TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_hosts_network ON hosts(network);
	CREATE INDEX IF NOT EXISTS idx_container_reservations_network ON container_reservations(network);
	CREATE INDEX IF NOT EXISTS idx_hosts_online ON hosts(is_online);
	CREATE INDEX IF NOT EXISTS idx_hosts_mac ON hosts(mac_address);
	CREATE INDEX IF NOT EXISTS idx_activities_timestamp ON activities(timestamp);
	CREATE INDEX IF NOT EXISTS idx_logs_timestamp ON logs(timestamp);
	`
	_, err := db.Exec(schema)
	return err
}

// Host methods
func (db *DB) GetHosts(network string) ([]Host, error) {
	query := `SELECT id, ip_address, mac_address, hostname, dns_name, network,
		is_online, has_dns_entry, has_dhcp_reservation, switch_name, switch_port,
		first_seen, last_seen, last_checked, source
		FROM hosts`
	args := []interface{}{}

	if network != "" {
		query += " WHERE network = ?"
		args = append(args, network)
	}
	query += " ORDER BY ip_address"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hosts []Host
	for rows.Next() {
		var h Host
		var lastSeen, lastChecked sql.NullTime
		var mac, hostname, dnsName, source, switchName, switchPort sql.NullString
		err := rows.Scan(&h.ID, &h.IPAddress, &mac, &hostname, &dnsName, &h.Network,
			&h.IsOnline, &h.HasDNSEntry, &h.HasDHCPReservation, &switchName, &switchPort,
			&h.FirstSeen, &lastSeen, &lastChecked, &source)
		if err != nil {
			return nil, err
		}
		if mac.Valid {
			h.MACAddress = mac.String
		}
		if hostname.Valid {
			h.Hostname = hostname.String
		}
		if dnsName.Valid {
			h.DNSName = dnsName.String
		}
		if source.Valid {
			h.Source = source.String
		}
		if switchName.Valid {
			h.SwitchName = switchName.String
		}
		if switchPort.Valid {
			h.SwitchPort = switchPort.String
		}
		if lastSeen.Valid {
			h.LastSeen = &lastSeen.Time
		}
		if lastChecked.Valid {
			h.LastChecked = &lastChecked.Time
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func (db *DB) GetHost(id int64) (*Host, error) {
	var h Host
	var lastSeen, lastChecked sql.NullTime
	var mac, hostname, dnsName, source, switchName, switchPort sql.NullString

	err := db.QueryRow(`SELECT id, ip_address, mac_address, hostname, dns_name, network,
		is_online, has_dns_entry, has_dhcp_reservation, switch_name, switch_port,
		first_seen, last_seen, last_checked, source
		FROM hosts WHERE id = ?`, id).Scan(&h.ID, &h.IPAddress, &mac, &hostname, &dnsName, &h.Network,
		&h.IsOnline, &h.HasDNSEntry, &h.HasDHCPReservation, &switchName, &switchPort,
		&h.FirstSeen, &lastSeen, &lastChecked, &source)
	if err != nil {
		return nil, err
	}
	if mac.Valid {
		h.MACAddress = mac.String
	}
	if hostname.Valid {
		h.Hostname = hostname.String
	}
	if dnsName.Valid {
		h.DNSName = dnsName.String
	}
	if source.Valid {
		h.Source = source.String
	}
	if switchName.Valid {
		h.SwitchName = switchName.String
	}
	if switchPort.Valid {
		h.SwitchPort = switchPort.String
	}
	if lastSeen.Valid {
		h.LastSeen = &lastSeen.Time
	}
	if lastChecked.Valid {
		h.LastChecked = &lastChecked.Time
	}
	return &h, nil
}

func (db *DB) GetHostByMAC(mac string) (*Host, error) {
	var h Host
	var lastSeen, lastChecked sql.NullTime
	var macAddr, hostname, dnsName, source, switchName, switchPort sql.NullString

	err := db.QueryRow(`SELECT id, ip_address, mac_address, hostname, dns_name, network,
		is_online, has_dns_entry, has_dhcp_reservation, switch_name, switch_port,
		first_seen, last_seen, last_checked, source
		FROM hosts WHERE mac_address = ?`, mac).Scan(&h.ID, &h.IPAddress, &macAddr, &hostname, &dnsName, &h.Network,
		&h.IsOnline, &h.HasDNSEntry, &h.HasDHCPReservation, &switchName, &switchPort,
		&h.FirstSeen, &lastSeen, &lastChecked, &source)
	if err != nil {
		return nil, err
	}
	if macAddr.Valid {
		h.MACAddress = macAddr.String
	}
	if hostname.Valid {
		h.Hostname = hostname.String
	}
	if dnsName.Valid {
		h.DNSName = dnsName.String
	}
	if source.Valid {
		h.Source = source.String
	}
	if switchName.Valid {
		h.SwitchName = switchName.String
	}
	if switchPort.Valid {
		h.SwitchPort = switchPort.String
	}
	if lastSeen.Valid {
		h.LastSeen = &lastSeen.Time
	}
	if lastChecked.Valid {
		h.LastChecked = &lastChecked.Time
	}
	return &h, nil
}

func (db *DB) UpsertHost(h *Host) (int64, bool, error) {
	var existingID int64
	err := db.QueryRow("SELECT id FROM hosts WHERE ip_address = ? AND network = ?", h.IPAddress, h.Network).Scan(&existingID)

	if err == sql.ErrNoRows {
		result, err := db.Exec(`INSERT INTO hosts (ip_address, mac_address, hostname, dns_name, network,
			is_online, has_dns_entry, has_dhcp_reservation, switch_name, switch_port,
			first_seen, last_seen, last_checked, source)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			h.IPAddress, nullString(h.MACAddress), nullString(h.Hostname), nullString(h.DNSName), h.Network,
			h.IsOnline, h.HasDNSEntry, h.HasDHCPReservation, nullString(h.SwitchName), nullString(h.SwitchPort),
			h.FirstSeen, h.LastSeen, h.LastChecked, nullString(h.Source))
		if err != nil {
			return 0, false, err
		}
		id, _ := result.LastInsertId()
		return id, true, nil
	} else if err != nil {
		return 0, false, err
	}

	_, err = db.Exec(`UPDATE hosts SET mac_address = COALESCE(?, mac_address),
		hostname = COALESCE(?, hostname), dns_name = ?, is_online = ?, has_dns_entry = ?,
		has_dhcp_reservation = ?, switch_name = COALESCE(?, switch_name), switch_port = COALESCE(?, switch_port),
		last_seen = ?, last_checked = ?, source = COALESCE(?, source)
		WHERE id = ?`,
		nullString(h.MACAddress), nullString(h.Hostname), nullString(h.DNSName),
		h.IsOnline, h.HasDNSEntry, h.HasDHCPReservation,
		nullString(h.SwitchName), nullString(h.SwitchPort),
		h.LastSeen, h.LastChecked, nullString(h.Source), existingID)
	return existingID, false, err
}

func (db *DB) UpdateHostStatus(ip, network string, online bool, lastSeen *time.Time) error {
	_, err := db.Exec(`UPDATE hosts SET is_online = ?, last_seen = ?, last_checked = ? WHERE ip_address = ? AND network = ?`,
		online, lastSeen, time.Now(), ip, network)
	return err
}

func (db *DB) UpdateHostSwitchPort(mac, switchName, switchPort string) error {
	_, err := db.Exec(`UPDATE hosts SET switch_name = ?, switch_port = ? WHERE mac_address = ?`,
		switchName, switchPort, mac)
	return err
}

// Activity methods
func (db *DB) AddActivity(a *Activity) error {
	_, err := db.Exec(`INSERT INTO activities (event_type, host_id, ip_address, network, message, details)
		VALUES (?, ?, ?, ?, ?, ?)`,
		a.EventType, a.HostID, a.IPAddress, a.Network, a.Message, a.Details)
	return err
}

func (db *DB) GetActivities(limit int) ([]Activity, error) {
	rows, err := db.Query(`SELECT id, timestamp, event_type, host_id, ip_address, network, message, details
		FROM activities ORDER BY timestamp DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var activities []Activity
	for rows.Next() {
		var a Activity
		var hostID sql.NullInt64
		var ip, network, details sql.NullString
		err := rows.Scan(&a.ID, &a.Timestamp, &a.EventType, &hostID, &ip, &network, &a.Message, &details)
		if err != nil {
			return nil, err
		}
		if hostID.Valid {
			a.HostID = &hostID.Int64
		}
		if ip.Valid {
			a.IPAddress = ip.String
		}
		if network.Valid {
			a.Network = network.String
		}
		if details.Valid {
			a.Details = details.String
		}
		activities = append(activities, a)
	}
	return activities, nil
}

// Log methods
func (db *DB) AddLog(level, source, message string) error {
	_, err := db.Exec(`INSERT INTO logs (level, source, message) VALUES (?, ?, ?)`, level, source, message)
	return err
}

func (db *DB) GetLogs(limit int, level string) ([]Log, error) {
	query := `SELECT id, timestamp, level, source, message FROM logs`
	args := []interface{}{}

	if level != "" {
		query += " WHERE level = ?"
		args = append(args, level)
	}
	query += " ORDER BY timestamp DESC LIMIT ?"
	args = append(args, limit)

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []Log
	for rows.Next() {
		var l Log
		var source sql.NullString
		err := rows.Scan(&l.ID, &l.Timestamp, &l.Level, &source, &l.Message)
		if err != nil {
			return nil, err
		}
		if source.Valid {
			l.Source = source.String
		}
		logs = append(logs, l)
	}
	return logs, nil
}

func (db *DB) ClearLogs() error {
	_, err := db.Exec("DELETE FROM logs")
	return err
}

// Network methods
func (db *DB) GetNetworks() ([]Network, error) {
	rows, err := db.Query(`SELECT n.id, n.cidr, n.name, n.description, n.gateway, n.dns_domain, n.is_active, n.last_scan,
		(SELECT COUNT(*) FROM hosts WHERE network = n.cidr) as host_count,
		(SELECT COUNT(*) FROM hosts WHERE network = n.cidr AND is_online = 1) as online_count
		FROM networks n ORDER BY n.cidr`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var networks []Network
	for rows.Next() {
		var n Network
		var name, desc, gateway, dnsDomain sql.NullString
		var lastScan sql.NullTime
		err := rows.Scan(&n.ID, &n.CIDR, &name, &desc, &gateway, &dnsDomain, &n.IsActive, &lastScan, &n.HostCount, &n.OnlineCount)
		if err != nil {
			return nil, err
		}
		if name.Valid {
			n.Name = name.String
		}
		if desc.Valid {
			n.Description = desc.String
		}
		if gateway.Valid {
			n.Gateway = gateway.String
		}
		if dnsDomain.Valid {
			n.DNSDomain = dnsDomain.String
		}
		if lastScan.Valid {
			n.LastScan = &lastScan.Time
		}
		networks = append(networks, n)
	}
	return networks, nil
}

func (db *DB) GetNetwork(cidr string) (*Network, error) {
	var n Network
	var name, desc, gateway, dnsDomain sql.NullString
	var lastScan sql.NullTime

	err := db.QueryRow(`SELECT n.id, n.cidr, n.name, n.description, n.gateway, n.dns_domain, n.is_active, n.last_scan,
		(SELECT COUNT(*) FROM hosts WHERE network = n.cidr) as host_count,
		(SELECT COUNT(*) FROM hosts WHERE network = n.cidr AND is_online = 1) as online_count
		FROM networks n WHERE n.cidr = ?`, cidr).Scan(&n.ID, &n.CIDR, &name, &desc, &gateway, &dnsDomain, &n.IsActive, &lastScan, &n.HostCount, &n.OnlineCount)
	if err != nil {
		return nil, err
	}
	if name.Valid {
		n.Name = name.String
	}
	if desc.Valid {
		n.Description = desc.String
	}
	if gateway.Valid {
		n.Gateway = gateway.String
	}
	if dnsDomain.Valid {
		n.DNSDomain = dnsDomain.String
	}
	if lastScan.Valid {
		n.LastScan = &lastScan.Time
	}
	return &n, nil
}

func (db *DB) UpsertNetwork(n *Network) error {
	_, err := db.Exec(`INSERT INTO networks (cidr, name, description, gateway, dns_domain, is_active)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(cidr) DO UPDATE SET name = ?, description = ?, gateway = ?, dns_domain = ?, is_active = ?`,
		n.CIDR, n.Name, n.Description, n.Gateway, n.DNSDomain, n.IsActive,
		n.Name, n.Description, n.Gateway, n.DNSDomain, n.IsActive)
	return err
}

func (db *DB) UpdateNetworkLastScan(cidr string) error {
	_, err := db.Exec("UPDATE networks SET last_scan = ? WHERE cidr = ?", time.Now(), cidr)
	return err
}

// Switch methods
func (db *DB) GetSwitches() ([]Switch, error) {
	rows, err := db.Query(`SELECT id, name, host, community, model, port_count FROM switches ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var switches []Switch
	for rows.Next() {
		var s Switch
		var community, model sql.NullString
		var portCount sql.NullInt64
		err := rows.Scan(&s.ID, &s.Name, &s.Host, &community, &model, &portCount)
		if err != nil {
			return nil, err
		}
		if community.Valid {
			s.Community = community.String
		}
		if model.Valid {
			s.Model = model.String
		}
		if portCount.Valid {
			s.PortCount = int(portCount.Int64)
		}
		switches = append(switches, s)
	}
	return switches, nil
}

func (db *DB) UpsertSwitch(s *Switch) error {
	_, err := db.Exec(`INSERT INTO switches (name, host, community, model, port_count)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET host = ?, community = ?, model = ?, port_count = ?`,
		s.Name, s.Host, s.Community, s.Model, s.PortCount,
		s.Host, s.Community, s.Model, s.PortCount)
	return err
}

// Stats
type Stats struct {
	TotalHosts   int `json:"total_hosts"`
	OnlineHosts  int `json:"online_hosts"`
	OfflineHosts int `json:"offline_hosts"`
	WithDNS      int `json:"with_dns"`
	WithDHCP     int `json:"with_dhcp"`
	Networks     int `json:"networks"`
}

func (db *DB) GetStats() (*Stats, error) {
	var s Stats
	err := db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM hosts) as total,
		(SELECT COUNT(*) FROM hosts WHERE is_online = 1) as online,
		(SELECT COUNT(*) FROM hosts WHERE is_online = 0) as offline,
		(SELECT COUNT(*) FROM hosts WHERE has_dns_entry = 1) as dns,
		(SELECT COUNT(*) FROM hosts WHERE has_dhcp_reservation = 1) as dhcp,
		(SELECT COUNT(*) FROM networks) as networks`).Scan(&s.TotalHosts, &s.OnlineHosts, &s.OfflineHosts, &s.WithDNS, &s.WithDHCP, &s.Networks)
	return &s, err
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// Container Reservation methods
func (db *DB) GetContainerReservation(name string) (*ContainerReservation, error) {
	var r ContainerReservation
	var mac sql.NullString
	err := db.QueryRow(`SELECT id, name, ip, network, mac, created_at FROM container_reservations WHERE name = ?`, name).
		Scan(&r.ID, &r.Name, &r.IP, &r.Network, &mac, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	if mac.Valid {
		r.MAC = mac.String
	}
	return &r, nil
}

func (db *DB) GetContainerReservationsForNetwork(network string) ([]ContainerReservation, error) {
	rows, err := db.Query(`SELECT id, name, ip, network, mac, created_at FROM container_reservations WHERE network = ?`, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reservations []ContainerReservation
	for rows.Next() {
		var r ContainerReservation
		var mac sql.NullString
		err := rows.Scan(&r.ID, &r.Name, &r.IP, &r.Network, &mac, &r.CreatedAt)
		if err != nil {
			return nil, err
		}
		if mac.Valid {
			r.MAC = mac.String
		}
		reservations = append(reservations, r)
	}
	return reservations, nil
}

func (db *DB) SaveContainerReservation(r *ContainerReservation) error {
	_, err := db.Exec(`INSERT INTO container_reservations (name, ip, network, mac) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET ip = ?, network = ?, mac = ?`,
		r.Name, r.IP, r.Network, nullString(r.MAC),
		r.IP, r.Network, nullString(r.MAC))
	return err
}

func (db *DB) DeleteContainerReservation(name string) error {
	_, err := db.Exec(`DELETE FROM container_reservations WHERE name = ?`, name)
	return err
}

func (db *DB) DeleteHost(id int64) error {
	_, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, id)
	return err
}

func (db *DB) DeleteHostByIP(ip, network string) error {
	_, err := db.Exec(`DELETE FROM hosts WHERE ip_address = ? AND network = ?`, ip, network)
	return err
}

func (db *DB) GetAllContainerReservations() ([]ContainerReservation, error) {
	rows, err := db.Query(`SELECT id, name, ip, network, mac, created_at FROM container_reservations ORDER BY network, ip`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reservations []ContainerReservation
	for rows.Next() {
		var r ContainerReservation
		var mac sql.NullString
		err := rows.Scan(&r.ID, &r.Name, &r.IP, &r.Network, &mac, &r.CreatedAt)
		if err != nil {
			return nil, err
		}
		if mac.Valid {
			r.MAC = mac.String
		}
		reservations = append(reservations, r)
	}
	return reservations, nil
}
