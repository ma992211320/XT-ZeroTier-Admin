package panel

// PrintCall 收费打印接口。账户令牌始终只发到 HTTPS 面板，不发给远程电脑。
func (c *Client) PrintCall(token, operation string, body any, out any) error {
	raw, err := c.do("POST", "/api/print-billing/"+operation, token, body)
	if err != nil {
		return err
	}
	return decodeData(raw, out)
}
