package domain

type (
	// FillStatus is a closed set of fill completeness statuses.
	FillStatus interface{ fillStatus() }
	// FullFill identifies a fill ending a full-tank interval.
	FullFill struct{}
	// PartialFill identifies a fill accumulated until a later full fill.
	PartialFill struct{}
)

func (FullFill) fillStatus()    {}
func (PartialFill) fillStatus() {}
