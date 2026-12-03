package api_test

import "testing"

func TestSSOProviderWritesRequireRolesManage(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "sso-admin@x.test", "admin")
	manager := newActor(t, h, pool, "sso-manager@x.test", "end_user")
	customRole(t, h, pool, admin, "sso-settings-manager", manager, "settings:manage")
	path := "/api/v1/sso-providers"
	expect(t, manager.do(h, "GET", path, ""), 200, "view provider settings")
	expect(t, manager.do(h, "PUT", path+"/example", "{}"), 403, "write provider settings")
	expect(t, manager.do(h, "DELETE", path+"/example", ""), 403, "delete provider")
}
