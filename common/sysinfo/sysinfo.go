package sysinfo

type Usage struct {
	Total uint64
	Used  uint64
}

type Status struct {
	CPU  float64
	Mem  Usage
	Swap Usage
	Disk Usage
}
