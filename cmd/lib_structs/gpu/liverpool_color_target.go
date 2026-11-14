package gpu

import (
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
)

type LiverpoolColorTarget struct {
	Base                   reg.GpuMemoryBase
	Width, Height          uint16
	Pitch                  reg.CbColorPitch
	Slice                  uint32
	View                   reg.CbColorView
	Info                   reg.CbColorInfo
	Attrib                 reg.CbColorAttrib
	BlendControl           reg.CbBlendControl
	ClearWord0, ClearWord1 uint32
	Cmask                  reg.GpuMemoryBase
}

func (l *Liverpool) colorTargets() (targets [8]LiverpoolColorTarget) {
	const stride = GREG_MM_CB_COLOR1_BASE - GREG_MM_CB_COLOR0_BASE
	for i := range targets {
		slot := i
		offset := uint32(slot * stride)
		context := l.Registers.Context[:]
		targets[i] = LiverpoolColorTarget{
			Base:  reg.GpuMemoryBase(context[GREG_MM_CB_COLOR0_BASE+offset]),
			Width: uint16(l.Registers.CbColorExtent[slot]), Height: uint16(l.Registers.CbColorExtent[slot] >> 16),
			Pitch:        reg.CbColorPitch(context[GREG_MM_CB_COLOR0_PITCH+offset]),
			Slice:        context[GREG_MM_CB_COLOR0_SLICE+offset],
			View:         reg.CbColorView(context[GREG_MM_CB_COLOR0_VIEW+offset]),
			Info:         reg.CbColorInfo(context[GREG_MM_CB_COLOR0_INFO+offset]),
			Attrib:       reg.CbColorAttrib(context[GREG_MM_CB_COLOR0_ATTRIB+offset]),
			BlendControl: reg.CbBlendControl(context[GREG_MM_CB_BLEND0_CONTROL+uint32(slot)]),
			ClearWord0:   context[GREG_MM_CB_COLOR0_CLEAR_WORD0+offset],
			ClearWord1:   context[GREG_MM_CB_COLOR0_CLEAR_WORD1+offset],
			Cmask:        reg.GpuMemoryBase(context[GREG_MM_CB_COLOR0_CMASK+offset]),
		}
	}
	return
}
