# NetMan - Network Manager

A network monitoring and provisioning tool designed for MikroTik-based networks. Runs as a container on MikroTik RouterOS and provides:

- DHCP lease monitoring from multiple routers
- Host discovery and tracking (IP, MAC, hostname, DNS)
- Switch/port location tracking via SNMP with LLDP uplink detection
- DNS and DHCP provisioning APIs
- Container IP reservation system
- Web UI with HTMX

## Features

### Host Monitoring
- Scans DHCP leases from multiple MikroTik routers
- Tracks host online/offline status via ping
- Reverse DNS lookups for hostname discovery
- Auto-discovers networks from DHCP data

### Switch/Port Tracking
- SNMP-based MAC address table scanning
- LLDP/MNDP neighbor discovery for uplink detection
- Accurate port assignment (excludes infrastructure devices on uplink ports)
- Supports MikroTik switches and access points

### Provisioning APIs
- Container IP reservation (allocates from 200+ range)
- DNS record management (A, PTR, CNAME)
- DHCP reservation management
- Auto-creates reverse PTR records

## Configuration

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `80` | Web server port |
| `DATABASE_PATH` | `/data/netman.db` | SQLite database path |
| `CONFIG_FILE` | `/data/config.json` | JSON config file path |
| `SSH_KEY_FILE` | `/root/.ssh/id_rsa` | SSH private key for router access |
| `DNS_SERVER` | `dnsx.gw.lo` | DNS server for lookups and provisioning |
| `SNMP_COMMUNITY` | `public` | Default SNMP community string |
| `DHCP_SCAN_INTERVAL` | `300` | Seconds between DHCP scans |
| `PING_SCAN_INTERVAL` | `60` | Seconds between ping scans |
| `DNS_CHECK_INTERVAL` | `300` | Seconds between DNS checks |
| `SWITCH_SCAN_INTERVAL` | `300` | Seconds between switch scans |

### Config File (config.json)

```json
{
  "routers": [
    {
      "name": "main",
      "host": "192.168.1.1",
      "user": "admin",
      "key_file": "/root/.ssh/id_rsa",
      "type": "mikrotik"
    },
    {
      "name": "rose",
      "host": "192.168.1.88",
      "user": "admin",
      "key_file": "/root/.ssh/id_rsa",
      "type": "mikrotik"
    }
  ],
  "switches": [
    {"name": "router", "host": "192.168.1.1", "community": "public"},
    {"name": "cap01", "host": "192.168.1.254", "community": "public"},
    {"name": "cap02", "host": "192.168.1.253", "community": "public"},
    {"name": "cap03", "host": "192.168.1.252", "community": "public"},
    {"name": "rose", "host": "192.168.1.88", "community": "public"}
  ],
  "dns_server": "192.168.1.51",
  "static_networks": ["10.19.33.0/24"]
}
```

## API Reference

### Monitoring APIs

#### GET /api/stats
Returns overall statistics.
```json
{"total_hosts":103,"online_hosts":38,"offline_hosts":65,"with_dns":50,"with_dhcp":103,"networks":4}
```

#### GET /api/hosts
Returns all hosts. Optional `?network=192.168.10.0/24` filter.
```json
[
  {
    "id": 1,
    "ip_address": "192.168.10.10",
    "mac_address": "aa:bb:cc:dd:ee:ff",
    "hostname": "server1",
    "dns_name": "server1.g10.lo",
    "network": "192.168.10.0/24",
    "is_online": true,
    "switch_name": "rose",
    "switch_port": "qsfp28-2-1"
  }
]
```

#### GET /api/hosts/{id}
Returns a single host by ID.

#### GET /api/networks
Returns all discovered networks with host counts.

#### GET /api/activities
Returns recent activity events (new hosts, online/offline changes).

#### GET /api/logs
Returns recent log entries.

### Scan Triggers

#### POST /api/scan/dhcp
Triggers immediate DHCP scan of all routers.

#### POST /api/scan/ping
Triggers immediate ping scan of all hosts.

#### POST /api/scan/dns
Triggers immediate DNS check for all hosts.

#### POST /api/scan/switch
Triggers immediate switch/port scan via SNMP.

### Provisioning APIs

#### POST /api/provision/container
Request or retrieve an IP address for a container. Allocates from 200-254 range.

**Request:**
```json
{
  "name": "mycontainer.g10.lo",
  "network": "192.168.10.0/24",
  "mac": "aa:bb:cc:dd:ee:ff"
}
```
- `name` (required): Container FQDN
- `network` (optional): Network CIDR, inferred from name if omitted
- `mac` (optional): Container MAC address

**Response:**
```json
{
  "name": "mycontainer.g10.lo",
  "ip": "192.168.10.202",
  "network": "192.168.10.0/24",
  "is_new": true
}
```

Network is inferred from domain:
- `*.g10.lo` → `192.168.10.0/24`
- `*.g11.lo` → `192.168.11.0/24`
- `*.gw.lo` → `192.168.1.0/24`
- `*.bm.lo` → `10.19.33.0/24`

#### POST /api/provision/dns
Add a DNS record.

**Request:**
```json
{
  "name": "server1.g10.lo",
  "type": "A",
  "value": "192.168.10.50",
  "reverse": true
}
```
- `name` (required): FQDN
- `type` (optional): Record type, default "A"
- `value` (required): IP address or hostname
- `reverse` (optional): Auto-create PTR record

#### DELETE /api/provision/dns
Delete a DNS record.

**Request:**
```json
{
  "name": "server1.g10.lo",
  "type": "A"
}
```

#### POST /api/provision/dhcp
Add a DHCP reservation.

**Request:**
```json
{
  "ip": "192.168.10.50",
  "mac": "aa:bb:cc:dd:ee:ff",
  "name": "server1.g10.lo"
}
```

#### DELETE /api/provision/dhcp
Delete a DHCP reservation.

**Request:**
```json
{
  "ip": "192.168.10.50"
}
```
Or by MAC:
```json
{
  "mac": "aa:bb:cc:dd:ee:ff"
}
```

## Deployment

### Prerequisites
- MikroTik RouterOS with container support
- SSH key authentication configured on routers
- SNMP enabled on switches/APs
- PowerDNS for DNS provisioning

### Build and Deploy

```bash
# Create virtual environment
python3 -m venv venv
source venv/bin/activate
pip install fabric

# Build and deploy
python3 deploy_network.py redeploy
```

### Deploy Script Commands

```bash
python3 deploy_network.py build     # Build and upload container image
python3 deploy_network.py deploy    # Deploy container to rose
python3 deploy_network.py delete    # Delete container from rose
python3 deploy_network.py redeploy  # Delete, build, and deploy
```

### Network Configuration

The deploy script configures the container for the 192.168.10.x network by default. Edit `deploy_network.py` to change:

```python
mkpod.set_config(
    network="192.168.10",
    gateway="192.168.10.1",
    bridge="bridge"
)
```

## SNMP Setup

Enable SNMP on MikroTik devices for switch/port tracking:

```
/snmp/set enabled=yes
```

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                        NetMan Container                      │
│  ┌─────────┐  ┌─────────┐  ┌─────────┐  ┌─────────────────┐ │
│  │  DHCP   │  │  Ping   │  │  DNS    │  │  Switch/SNMP    │ │
│  │ Scanner │  │ Scanner │  │ Scanner │  │    Scanner      │ │
│  └────┬────┘  └────┬────┘  └────┬────┘  └────────┬────────┘ │
│       │            │            │                 │          │
│       └────────────┴────────────┴─────────────────┘          │
│                           │                                  │
│                    ┌──────┴──────┐                          │
│                    │   SQLite    │                          │
│                    │   Database  │                          │
│                    └──────┬──────┘                          │
│                           │                                  │
│                    ┌──────┴──────┐                          │
│                    │ Web Server  │                          │
│                    │  (Gorilla)  │                          │
│                    └─────────────┘                          │
└─────────────────────────────────────────────────────────────┘
         │                    │                    │
         ▼                    ▼                    ▼
   ┌──────────┐        ┌──────────┐         ┌──────────┐
   │ Routers  │        │ Switches │         │   DNS    │
   │  (SSH)   │        │  (SNMP)  │         │ (PowerDNS)│
   └──────────┘        └──────────┘         └──────────┘
```

## Web UI

Access the web interface at `http://network.g10.lo/`

Features:
- Dashboard with network statistics
- Host list with search and filtering
- Network overview with expandable host lists
- Activity log
- System logs

## License

Internal use only.
