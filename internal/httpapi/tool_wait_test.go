package httpapi

import "testing"

func TestRemovingAToolWhileBoDecides(t *testing.T) {
	t.Parallel()
	c := asks(t)
	c.ana.expect("DELETE", c.one(), "", 204, "")
	c.bo.expect("GET", c.acme+"/agents/"+c.claude+"/tools", "", 200, `{"tools":[]}`)
	if err := c.ana.tools.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.decides(c.ana, 1, "once", 403)
	c.decides(c.bo, 1, "once", 204)
	c.goesOn()
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, `"state":"done"`)
	if len(c.ana.tool.Calls()) != 1 {
		t.Fatal("the paused run should keep the tool for this call")
	}
	c.ana.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"decidedBy":"Bo"`)
}
