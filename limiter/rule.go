package limiter

import (
	"regexp"

	"github.com/InazumaV/V2bX/api/panel"
	log "github.com/sirupsen/logrus"
)

func (l *Limiter) CheckDomainRule(destination string) (reject bool) {
	l.ruleMu.RLock()
	rules := l.DomainRules
	l.ruleMu.RUnlock()
	for i := range rules {
		if rules[i].MatchString(destination) {
			return true
		}
	}
	return false
}

func (l *Limiter) CheckProtocolRule(protocol string) (reject bool) {
	l.ruleMu.RLock()
	rules := l.ProtocolRules
	l.ruleMu.RUnlock()
	for i := range rules {
		if rules[i] == protocol {
			return true
		}
	}
	return false
}

func (l *Limiter) UpdateRule(rule *panel.Rules) error {
	if rule == nil {
		return nil
	}
	domainRules := make([]*regexp.Regexp, 0, len(rule.Regexp))
	for i := range rule.Regexp {
		re, err := regexp.Compile(rule.Regexp[i])
		if err != nil {
			log.WithFields(log.Fields{
				"pattern": rule.Regexp[i],
				"err":     err,
			}).Warn("Compile domain rule regexp failed, skipping")
			continue
		}
		domainRules = append(domainRules, re)
	}
	protocolRules := make([]string, len(rule.Protocol))
	copy(protocolRules, rule.Protocol)

	l.ruleMu.Lock()
	l.DomainRules = domainRules
	l.ProtocolRules = protocolRules
	l.ruleMu.Unlock()
	return nil
}
