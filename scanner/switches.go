package scanner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"netman/config"
	"netman/models"
)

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

func (s *Scanner) switchScanLoop(ctx context.Context) {
	if len(s.cfg.Switches) == 0 {
		return
	}

	time.Sleep(20 * time.Second)
	s.scanAllSwitches()

	ticker := time.NewTicker(time.Duration(s.cfg.SwitchScanInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scanAllSwitches()
		}
	}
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

	// Update hosts with switch/port info
	for mac, bridgePort := range macTable {
		ifIndex, ok := portToIfIndex[bridgePort]
		if !ok {
			ifIndex = bridgePort // Fallback to bridge port number
		}

		portName := fmt.Sprintf("%d", ifIndex)
		if name, ok := ifNames[ifIndex]; ok {
			portName = name
		}

		// Normalize MAC format
		normalizedMAC := normalizeMACForDB(mac)

		// Update host record
		s.db.UpdateHostSwitchPort(normalizedMAC, sw.Name, portName)
	}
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
