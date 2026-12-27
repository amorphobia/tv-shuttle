package rtspreplay

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// RedirectNetworks is a read-only set of IPv4 prefix and TCP port pairs.
// Each prefix owns its port set, including when prefixes overlap.
type RedirectNetworks []redirectNetwork

type redirectNetwork struct {
	prefix netip.Prefix
	ports  map[uint16]bool
}

// ParseRedirectNetworks compiles CIDR:PORT[,PORT] entries before publication.
// Reject host bits rather than silently expanding a mistyped address.
func ParseRedirectNetworks(values []string) (RedirectNetworks, error) {
	rules := make(RedirectNetworks, 0, len(values))
	for _, value := range values {
		network, list, ok := strings.Cut(value, ":")
		prefix, err := netip.ParsePrefix(network)
		if !ok || err != nil || !prefix.Addr().Is4() || prefix.Bits() == 0 || prefix != prefix.Masked() {
			return nil, errors.New("expected IPv4 network and explicit TCP ports")
		}
		ports := make(map[uint16]bool)
		for item := range strings.SplitSeq(list, ",") {
			port, err := strconv.ParseUint(item, 10, 16)
			if err != nil || port == 0 || item[0] == '0' {
				return nil, errors.New("expected a decimal TCP port")
			}
			ports[uint16(port)] = true
		}
		rules = append(rules, redirectNetwork{prefix, ports})
	}
	return rules, nil
}

// Allows checks the literal dial address. Never resolve names for a CIDR match.
func (rules RedirectNetworks) Allows(address string) bool {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !target.Addr().Is4() {
		return false
	}
	for _, rule := range rules {
		if rule.prefix.Contains(target.Addr()) && rule.ports[target.Port()] {
			return true
		}
	}
	return false
}
