package core

import "testing"

func TestDefaultWechatMitmRuleOnlyMatchesRequiredDomains(t *testing.T) {
	rules := &RuleSet{}
	if err := rules.Load(defaultMitmRule); err != nil {
		t.Fatalf("load default MITM rule: %v", err)
	}

	shouldMitm := []string{
		"finder.video.qq.com",
		"finder.video.qq.com:443",
		"res.wx.qq.com",
		"wxapp.tc.qq.com",
		"channels.weixin.qq.com",
		"mp.weixin.qq.com",
	}
	for _, host := range shouldMitm {
		if !rules.shouldMitm(host) {
			t.Fatalf("expected %q to be MITM'd by default rule", host)
		}
	}

	shouldPassThrough := []string{
		"huggingface.co",
		"aigoapi.com",
		"ipapi.co",
		"example.com",
	}
	for _, host := range shouldPassThrough {
		if rules.shouldMitm(host) {
			t.Fatalf("expected %q to pass through default rule", host)
		}
	}
}

func TestNormalizeMitmRuleMigratesOldWildcardDefault(t *testing.T) {
	if got := normalizeMitmRule("*"); got != defaultMitmRule {
		t.Fatalf("expected old wildcard default to migrate to default rule, got %q", got)
	}
}

func TestNormalizeMitmRulePreservesCustomNonEmptyRule(t *testing.T) {
	custom := "*.example.com\n!api.example.com"
	if got := normalizeMitmRule(custom); got != custom {
		t.Fatalf("expected custom rule to be preserved, got %q", got)
	}
}
