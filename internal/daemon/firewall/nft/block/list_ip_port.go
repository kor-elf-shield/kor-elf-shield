package block

import (
	"fmt"
	"net"
	"strings"

	nft "git.kor-elf.net/kor-elf-shield/go-nftables-client/contract"
	"git.kor-elf.net/kor-elf-shield/go-nftables-client/family"
	nftFirewall "git.kor-elf.net/kor-elf-shield/kor-elf-shield/internal/daemon/firewall/nft"
	"git.kor-elf.net/kor-elf-shield/kor-elf-shield/internal/daemon/firewall/nft/rule"
	"git.kor-elf.net/kor-elf-shield/kor-elf-shield/internal/daemon/firewall/types"
)

type ListIPWithPort interface {
	// AddIP Add an IP address to the list.
	AddIP(addr net.IP, ports []types.L4Port, banSeconds uint32) error

	// AddBatchIP Add an IP address to the list.
	AddBatchIP(builder nft.BatchBuilder, addr net.IP, ports []types.L4Port, banSeconds uint32) error

	// DeleteIP Delete an IP address from the list.
	DeleteIP(addr net.IP, port types.L4Port) error

	// AddRuleToChain Add a rule to the parent chain.
	AddRuleToChain(chainAddRuleFunc rule.AddFunc, action string) error
}

type listIPWithPort struct {
	// We keep separate sets per IP family and L4 protocol (TCP/UDP).
	//
	// Why:
	// - Previously we used a composite key with `meta l4proto`:
	//   `ip/ip6 saddr . meta l4proto . th dport`.
	// - After kernel/nft updates this expression became unstable on some systems
	//   (parse/runtime incompatibilities depending on kernel + nft userspace combo).
	// - Splitting sets by protocol avoids `meta l4proto` entirely and uses explicit
	//   protocol matches (`tcp dport` / `udp dport`), which is more predictable.
	//
	// Trade-off:
	// - More sets/rules to manage, but higher compatibility and easier debugging.
	listIPv4TCP List
	listIPv4UDP List
	listIPv6TCP List
	listIPv6UDP List
}

func NewListIPWithPort(nft nftFirewall.NFT, builder nft.BatchBuilder, family family.Type, table string, name string) (ListIPWithPort, error) {
	listNameV4, listNameV6 := getNamesIP(name)

	listIPv4TCP, err := newList(nft, builder, family, table, listNameV4+"_tcp", "type ipv4_addr . inet_service; flags interval, timeout;")
	if err != nil {
		return nil, err
	}
	listIPv4UDP, err := newList(nft, builder, family, table, listNameV4+"_udp", "type ipv4_addr . inet_service; flags interval, timeout;")
	if err != nil {
		return nil, err
	}
	listIPv6TCP, err := newList(nft, builder, family, table, listNameV6+"_tcp", "type ipv6_addr . inet_service; flags interval, timeout;")
	if err != nil {
		return nil, err
	}
	listIPv6UDP, err := newList(nft, builder, family, table, listNameV6+"_udp", "type ipv6_addr . inet_service; flags interval, timeout;")
	if err != nil {
		return nil, err
	}

	return &listIPWithPort{
		listIPv4TCP: listIPv4TCP,
		listIPv4UDP: listIPv4UDP,
		listIPv6TCP: listIPv6TCP,
		listIPv6UDP: listIPv6UDP,
	}, nil
}

func NewListIPWithPortWithoutCommand(nft nftFirewall.NFT, family family.Type, table string, name string) ListIPWithPort {
	listNameV4, listNameV6 := getNamesIP(name)

	listIPv4TCP := newListWithoutCommand(nft, family, table, listNameV4+"_tcp")
	listIPv4UDP := newListWithoutCommand(nft, family, table, listNameV4+"_udp")
	listIPv6TCP := newListWithoutCommand(nft, family, table, listNameV6+"_tcp")
	listIPv6UDP := newListWithoutCommand(nft, family, table, listNameV6+"_udp")

	return &listIPWithPort{
		listIPv4TCP: listIPv4TCP,
		listIPv4UDP: listIPv4UDP,
		listIPv6TCP: listIPv6TCP,
		listIPv6UDP: listIPv6UDP,
	}
}

func (l *listIPWithPort) AddIP(addr net.IP, ports []types.L4Port, banSeconds uint32) error {
	if len(ports) == 0 {
		return fmt.Errorf("ports is empty")
	}

	var elementsTCP []string
	var elementsUDP []string

	for _, port := range ports {
		elementParts := []string{fmt.Sprintf("%s . %d", addr.String(), port.Number())}
		if banSeconds > 0 {
			elementParts = append(elementParts, "timeout", fmt.Sprintf("%ds", banSeconds))
		}

		proto := strings.ToLower(port.ProtocolString())
		switch {
		case proto == "tcp":
			elementsTCP = append(elementsTCP, strings.Join(elementParts, " "))
		case proto == "udp":
			elementsUDP = append(elementsUDP, strings.Join(elementParts, " "))
		default:
			return fmt.Errorf("unsupported protocol: %s", port.ProtocolString())
		}
	}

	if len(elementsTCP) > 0 {
		elementTCP := strings.Join(elementsTCP, ",")
		if addr.To4() != nil {
			if err := l.listIPv4TCP.AddElement(elementTCP); err != nil {
				return err
			}
		} else {
			if err := l.listIPv6TCP.AddElement(elementTCP); err != nil {
				return err
			}
		}
	}

	if len(elementsUDP) > 0 {
		elementUDP := strings.Join(elementsUDP, ",")
		if addr.To4() != nil {
			if err := l.listIPv4UDP.AddElement(elementUDP); err != nil {
				return err
			}
		} else {
			if err := l.listIPv6UDP.AddElement(elementUDP); err != nil {
				return err
			}
		}
	}

	return nil
}

func (l *listIPWithPort) AddBatchIP(builder nft.BatchBuilder, addr net.IP, ports []types.L4Port, banSeconds uint32) error {
	if len(ports) == 0 {
		return fmt.Errorf("ports is empty")
	}

	var elementsTCP []string
	var elementsUDP []string

	for _, port := range ports {
		elementParts := []string{fmt.Sprintf("%s . %d", addr.String(), port.Number())}
		if banSeconds > 0 {
			elementParts = append(elementParts, "timeout", fmt.Sprintf("%ds", banSeconds))
		}

		proto := strings.ToLower(port.ProtocolString())
		switch {
		case proto == "tcp":
			elementsTCP = append(elementsTCP, strings.Join(elementParts, " "))
		case proto == "udp":
			elementsUDP = append(elementsUDP, strings.Join(elementParts, " "))
		default:
			return fmt.Errorf("unsupported protocol: %s", port.ProtocolString())
		}
	}

	if len(elementsTCP) > 0 {
		elementTCP := strings.Join(elementsTCP, ",")
		if addr.To4() != nil {
			if err := l.listIPv4TCP.AddBatchElement(builder, elementTCP); err != nil {
				return err
			}
		} else {
			if err := l.listIPv6TCP.AddBatchElement(builder, elementTCP); err != nil {
				return err
			}
		}
	}

	if len(elementsUDP) > 0 {
		elementUDP := strings.Join(elementsUDP, ",")
		if addr.To4() != nil {
			if err := l.listIPv4UDP.AddBatchElement(builder, elementUDP); err != nil {
				return err
			}
		} else {
			if err := l.listIPv6UDP.AddBatchElement(builder, elementUDP); err != nil {
				return err
			}
		}
	}

	return nil
}

func (l *listIPWithPort) DeleteIP(addr net.IP, port types.L4Port) error {
	if addr == nil {
		return fmt.Errorf("IP address cannot be nil")
	}
	if port.ToString() == "" {
		return fmt.Errorf("port cannot be empty")
	}

	element := fmt.Sprintf("%s . %d", addr.String(), port.Number())
	proto := strings.ToLower(port.ProtocolString())
	switch {
	case proto == "tcp":
		if addr.To4() != nil {
			return l.listIPv4TCP.DeleteElement(element)
		}
		return l.listIPv6TCP.DeleteElement(element)
	case proto == "udp":
		if addr.To4() != nil {
			return l.listIPv4UDP.DeleteElement(element)
		}
		return l.listIPv6UDP.DeleteElement(element)
	default:
		return fmt.Errorf("unsupported protocol: %s", port.ProtocolString())
	}
}

func (l *listIPWithPort) AddRuleToChain(chainAddRuleFunc rule.AddFunc, action string) error {
	// IMPORTANT:
	// We intentionally do not use:
	//   ip/ip6 saddr . meta l4proto . th dport @<set>
	// because this pattern caused issues after kernel upgrades in some environments.
	//
	// Instead, we install explicit per-protocol rules and map them to dedicated sets.
	// This keeps rule evaluation explicit and avoids dependency on `meta l4proto`.

	ruleIPv4TCP := "ip saddr . tcp dport @" + l.listIPv4TCP.Name() + " " + action
	if err := chainAddRuleFunc(ruleIPv4TCP); err != nil {
		return err
	}

	ruleIPv4UDP := "ip saddr . udp dport @" + l.listIPv4UDP.Name() + " " + action
	if err := chainAddRuleFunc(ruleIPv4UDP); err != nil {
		return err
	}

	ruleIPv6TCP := "ip6 saddr . tcp dport @" + l.listIPv6TCP.Name() + " " + action
	if err := chainAddRuleFunc(ruleIPv6TCP); err != nil {
		return err
	}

	ruleIPv6UDP := "ip6 saddr . udp dport @" + l.listIPv6UDP.Name() + " " + action
	if err := chainAddRuleFunc(ruleIPv6UDP); err != nil {
		return err
	}

	return nil
}
