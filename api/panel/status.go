package panel

type ResourceUsage struct {
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
}

type NodeStatus struct {
	CPU  float64       `json:"cpu"`
	Mem  ResourceUsage `json:"mem"`
	Swap ResourceUsage `json:"swap"`
	Disk ResourceUsage `json:"disk"`
}

// ReportNodeStatus reports server CPU/memory/swap/disk usage to Xboard (/api/v1/server/UniProxy/status).
func (c *Client) ReportNodeStatus(status *NodeStatus) error {
	if status == nil {
		return nil
	}
	const path = "/api/v1/server/UniProxy/status"
	r, err := c.client.R().
		SetBody(status).
		ForceContentType("application/json").
		Post(path)
	if err = c.checkResponse(r, path, err); err != nil {
		return err
	}
	return nil
}
