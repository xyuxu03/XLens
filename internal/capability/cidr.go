package capability

type CIDRTool interface {
	Expand(cidr string, limit int) ([]string, error)
	CoalesceIPs(ips []string) ([]string, error)
	RangeToCIDRs(start, end string) ([]string, error)
	Subtract(from []string, remove []string) ([]string, error)
	Split(cidr string, parts int) ([]string, error)
	AddressCount(cidr string) (uint64, error)
}
