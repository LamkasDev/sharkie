package structs

const (
	DescriptorSetSlotGlobal = 0
	DescriptorSetSlotImages = 1
)

const (
	GlobalBindingAddressTranslation = 0

	ImageBindingSampledImages1D      = 0
	ImageBindingStorageImages1D      = 1
	ImageBindingSampledImages2D      = 2
	ImageBindingStorageImages2D      = 3
	ImageBindingSampledImages3D      = 4
	ImageBindingStorageImages3D      = 5
	ImageBindingSampledImages2DArray = 6
	ImageBindingStorageImages2DArray = 7

	// Each bind takes contiguous image table ranges, one per push constant
	// range, and pushes their bases. Slot 0 holds the fallback textures.
	// Geometry shaders share the vertex range after the vertex images.
	// Every image instruction takes its own slot, so the per-stage cap counts
	// instructions, not distinct T#s; binds allocate only the slots they use.
	ImageTableSize             = 16384
	MaxImagesPerStage          = 256
	GeometryImageBindingOffset = MaxImagesPerStage

	// Every buffer and scalar memory instruction takes its own address
	// translation slot, relative to its push constant range's base. Vertex,
	// hull, evaluation and geometry shaders share the vertex range, each
	// starting MemoryBindingsPerStage after the previous one.
	MemoryBindingsPerStage = 1024
)
