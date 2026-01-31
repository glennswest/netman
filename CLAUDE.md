# Netman Project Context

## Container Deployment

| Container | IP Address | Network | veth | Bridge |
|-----------|------------|---------|------|--------|
| network.gw.lo (netman) | 192.168.10.201 | g10 | veth2 | bridge |
| console.g11.lo | 192.168.11.200 | g11 | veth1 | bridge-boot |
| pxe.g10.lo | 192.168.10.200 | g10 | veth4 | bridge |

**Rule**: Rose-based management containers use 192.168.10.200+ range. Console is on g11 (192.168.11.200) because it manages IPMI.

## Network Layout

| Network | CIDR | Purpose | DHCP Server |
|---------|------|---------|-------------|
| gw | 192.168.1.0/24 | Main LAN | main router (192.168.1.1) |
| g10 | 192.168.10.0/24 | Server network | dhcp10 on rose |
| g11 | 192.168.11.0/24 | IPMI/boot network | dhcp11 on rose |

## Server IP Scheme

Each server N gets:
- **a interface** (Intel primary): 192.168.10.(9+N) - e.g., server1=.10, server4=.13
- **b interface** (secondary): 192.168.10.(19+N) - e.g., server1=.20, server4=.23
- **IPMI**: 192.168.11.(9+N) - e.g., server1=.10, server4=.13

## Switch10 Port Mapping

| Ports | Server | IPs (a/b/ipmi) |
|-------|--------|----------------|
| sfp-sfpplus1,2 | server1 | .10/.20/.10 |
| sfp-sfpplus3,4 | server2 | .11/.21/.11 |
| sfp-sfpplus5,6 | server3 | .12/.22/.12 |
| sfp-sfpplus7,8 | server4 | .13/.23/.13 |
| sfp-sfpplus9,10 | server5 | .14/.24/.14 |
| sfp-sfpplus11,12 | server6 | .15/.25/.15 |
| sfp-sfpplus13,14 | server7 | .16/.26/.16 |
| sfp-sfpplus15,16 | server8 | .17/.27/.17 |

## Key MikroTik Devices

- **main router**: 192.168.1.1 (DHCP for gw network)
- **rose**: 192.168.1.88 (containers host, DHCP for g10/g11)
- **switch10**: 192.168.10.254 (server switch, SNMP enabled)
- **switch11**: 192.168.11.254 (IPMI switch)

## DNS Server

- **dnsx.gw.lo**: 192.168.1.51 (PowerDNS)
- Use `pdnsutil` for DNS changes
- Use `rec_control wipe-cache <name>` to clear cache after changes

## Critical DNS Entries (DO NOT CHANGE)

| Hostname | IP | Notes |
|----------|-----|-------|
| network.g10.lo | 192.168.10.201 | netman container - MUST be .201 |
| console.g11.lo | 192.168.11.200 | console container |
| pxe.g10.lo | 192.168.10.200 | PXE server |

**WARNING**: Containers are ALWAYS in the 200+ range. Never set these DNS entries to low IPs like .3

## Deploy Script

`deploy_network.py` handles building and deploying the container to rose.

## Auto-Provisioning

When a new server is detected on switch10:
1. Detect MAC on server ports via SNMP
2. Find current dynamic IP from hosts database
3. Wait for baremetalservices at that IP (port 8080)
4. Get interface info from baremetalservices
5. Create DHCP reservations and DNS entries
6. Configure IPMI

## Common Issues

- If netman isn't responding, check veth2 IP and bridge assignment
- Stale host entries can cause wrong IP lookups - delete them via API
- Console should ONLY query g11 network for IPMI hosts
- When a new server starts, it gets a random unused DHCP address which needs to be updated to the reserved IP, and the old dynamic entry deleted
- SSH key is baked into container image during build (not mounted) - don't mount /root

## Future Tasks

- Refactor DHCP management to use MikroTik REST API instead of SSH
- Refactor DNS management to use PowerDNS HTTP API instead of SSH
- Auto-increment version based on level of change

## Baremetalservices API

The baremetalservices running on servers use these endpoints (NOT /api/info):
- `GET /network` - List interfaces with name, mac, ipv4, state, driver
- `GET /macs` - Get eth0, eth1, ipmi MACs
- `GET /ipmi` - Get IPMI configuration
- `GET /system` - Get hostname and system info
- `POST /ipmi/reset` - Reset IPMI to admin/admin with DHCP

## PXE Image Dependencies (baremetalservices/pxeimage)

ipmitool requires these packages:
- `ipmitool-1.8.19-r1.apk` (community)
- `libcrypto3-3.3.6-r0.apk` (main)
- `readline-8.2.10-r0.apk` (main)
- `libncursesw-6.4_p20240420-r2.apk` (main) - NOT ncursesw or ncurses-libs
- IPMI kernel modules from `linux-lts-6.6.121-r0.apk` (extract only lib/modules/*/kernel/drivers/char/ipmi/*)

**Test on live server before rebuilding**: SSH to the PXE-booted server and install packages there first to verify dependencies.
