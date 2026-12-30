package redact

import (
	"strings"
	"testing"
)

func TestMaskYAMLAndPropertiesAndJSON(t *testing.T) {
	yamlInput := `spring:
  datasource:
    url: jdbc:mysql://127.0.0.1:3306/sales
    username: app_user
    password: MySecretPassword123 # inline comment
  redis:
    host: 10.0.0.2
    password: "quoted-redis-pwd"
jwt:
  secret-key: 'abc-jwt-secret'
  accessToken: tok_live_998877
  expireSeconds: 3600
`
	out := MaskContent(yamlInput)
	for _, leaked := range []string{"MySecretPassword123", "quoted-redis-pwd", "abc-jwt-secret", "tok_live_998877"} {
		if strings.Contains(out, leaked) {
			t.Errorf("secret %q was not masked:\n%s", leaked, out)
		}
	}
	for _, kept := range []string{"app_user", "10.0.0.2", "3600", "jdbc:mysql://127.0.0.1:3306/sales", "******"} {
		if !strings.Contains(out, kept) {
			t.Errorf("expected non-secret/mask %q to remain:\n%s", kept, out)
		}
	}

	propsInput := "db.password=TopSecret!\napp.api_key=ak_123456\napp.name=order-service\nurl=redis://:myredispwd@10.0.0.5:6379/0\n"
	propsOut := MaskContent(propsInput)
	for _, leaked := range []string{"TopSecret!", "ak_123456", "myredispwd"} {
		if strings.Contains(propsOut, leaked) {
			t.Errorf("props secret %q leaked:\n%s", leaked, propsOut)
		}
	}
	if !strings.Contains(propsOut, "app.name=order-service") {
		t.Errorf("expected app.name preserved:\n%s", propsOut)
	}

	jsonInput := `{"appName":"demo","clientSecret":"cs_9999","privateKey":"-----BEGIN RSA-----","port":8080}`
	jsonOut := MaskContent(jsonInput)
	if strings.Contains(jsonOut, "cs_9999") || strings.Contains(jsonOut, "BEGIN RSA") {
		t.Errorf("json secret leaked: %s", jsonOut)
	}
	if !strings.Contains(jsonOut, `"appName":"demo"`) || !strings.Contains(jsonOut, `"port":8080`) {
		t.Errorf("json non-secret damaged: %s", jsonOut)
	}
}
