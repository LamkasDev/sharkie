package spec

import . "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"

// Magic and version.
const (
	SpvMagic   = uint32(0x07230203)
	SpvVersion = uint32(0x00010300) // 1.3
	SpvGen     = uint32(0x534B4700) // "SKG\0"

	// SpvImageFormatR32ui is the image format image atomics require.
	SpvImageFormatR32ui = uint32(33)
)

// SPIR-V capabilities.
const (
	SpvCapShader                              = uint32(1)
	SpvCapAddresses                           = uint32(4)
	SpvCapInt64                               = uint32(11)
	SpvCapInt16                               = uint32(22)
	SpvCapClipDistance                        = uint32(32)
	SpvCapCullDistance                        = uint32(33)
	SpvCapInt8                                = uint32(39)
	SpvCapSampled1D                           = uint32(43)
	SpvCapImage1D                             = uint32(44)
	SpvCapSampledBuffer                       = uint32(46)
	SpvCapImageQuery                          = uint32(50)
	SpvCapInterpolationFunction               = uint32(52)
	SpvCapStorageImageReadWithoutFormat       = uint32(55)
	SpvCapStorageImageWriteWithoutFormat      = uint32(56)
	SpvCapGroupNonUniformBallot               = uint32(64)
	SpvCapGroupNonUniformShuffle              = uint32(65)
	SpvCapSubgroupBallotKHR                   = uint32(4423)
	SpvCapSignedZeroInfNanPreserve            = uint32(4466)
	SpvCapShaderNonUniform                    = uint32(5301)
	SpvCapRuntimeDescriptorArray              = uint32(5302)
	SpvCapSampledImageArrayNonUniformIndexing = uint32(5307)
	SpvCapPhysicalStorageBufferAddresses      = uint32(5347)
)

// SPIR-V built-in decorations.
const (
	SpvBuiltInPosition                  = uint32(0)
	SpvBuiltInPointSize                 = uint32(1)
	SpvBuiltInClipDistance              = uint32(3)
	SpvBuiltInCullDistance              = uint32(4)
	SpvBuiltInWorkgroupId               = uint32(26)
	SpvBuiltInLocalInvocationId         = uint32(27)
	SpvBuiltInFragCoord                 = uint32(15)
	SpvBuiltInFrontFacing               = uint32(17)
	SpvBuiltInFragDepth                 = uint32(22)
	SpvBuiltInSubgroupLocalInvocationId = uint32(41)
	SpvBuiltInVertexIndex               = uint32(42)
	SpvBuiltInInstanceIndex             = uint32(43)
)

// SPIR-V addressing models.
const (
	SpvAddrModelLogical                 = uint32(0)
	SpvAddrModelPhysicalStorageBuffer64 = uint32(5348)
)

// SPIR-V memory models.
const (
	SpvMemModelGLSL450 = uint32(1)
)

// SPIR-V execution models.
const (
	SpvExecModelVertex = uint32(iota)
	SpvExecModelTesselationControl
	SpvExecModelTesselationEvaluation
	SpvExecModelGeometry
	SpvExecModelFragment
	SpvExecModelGLCompute
	SpvExecModelKernel
)

var GncStageToSpvExecModel = map[GcnShaderStage]uint32{
	GcnShaderStageVertex:     SpvExecModelVertex,
	GcnShaderStageHull:       SpvExecModelTesselationControl,
	GcnShaderStageEvaluation: SpvExecModelTesselationEvaluation,
	GcnShaderStageGeometry:   SpvExecModelGeometry,
	GcnShaderStageFragment:   SpvExecModelFragment,
	GcnShaderStageCompute:    SpvExecModelGLCompute,
}

// SPIR-V execution modes.
const (
	SpvExecModeOriginUpperLeft    = uint32(7)
	SpvExecModeOriginLowerLeft    = uint32(8)
	SpvExecModeEarlyFragmentTests = uint32(9)
	SpvExecModeDepthReplacing     = uint32(12)
	SpvExecModeLocalSize          = uint32(17)

	SpvExecModeSignedZeroInfNanPreserve = uint32(4461)
)

// SPIR-V storage classes.
const (
	SpvStorageUniformConstant       = uint32(0)
	SpvStorageInput                 = uint32(1)
	SpvStorageUniform               = uint32(2)
	SpvStorageOutput                = uint32(3)
	SpvStorageWorkgroup             = uint32(4)
	SpvStoragePrivate               = uint32(6)
	SpvStorageFunction              = uint32(7)
	SpvStoragePushConstant          = uint32(9)
	SpvStorageImage                 = uint32(11)
	SpvStorageStorageBuffer         = uint32(12)
	SpvStoragePhysicalStorageBuffer = uint32(5349)
)

// SPIR-V scopes.
const (
	SpvScopeDevice    = uint32(1)
	SpvScopeWorkgroup = uint32(2)
	SpvScopeSubgroup  = uint32(3)
)

// SPIR-V decorations.
const (
	SpvDecorationBlock          = uint32(2)
	SpvDecorationArrayStride    = uint32(6)
	SpvDecorationBuiltIn        = uint32(11)
	SpvDecorationFlat           = uint32(14)
	SpvDecorationVolatile       = uint32(21)
	SpvDecorationNoContraction  = uint32(42)
	SpvDecorationCoherent       = uint32(23)
	SpvDecorationNonWritable    = uint32(24)
	SpvDecorationLocation       = uint32(30)
	SpvDecorationBinding        = uint32(33)
	SpvDecorationDescriptorSet  = uint32(34)
	SpvDecorationOffset         = uint32(35)
	SpvDecorationNonUniform     = uint32(5300)
	SpvDecorationAliasedPointer = uint32(5356)
)

// SPIR-V function, selection and loop control masks.
const (
	SpvFunctionControlNone  = uint32(0)
	SpvSelectionControlNone = uint32(0)
	SpvLoopControlNone      = uint32(0)
)

// SPIR-V memory access masks.
const (
	SpvMemoryAccessNone        = uint32(0)
	SpvMemoryAccessVolatile    = uint32(1)
	SpvMemoryAccessAligned     = uint32(2)
	SpvMemoryAccessNontemporal = uint32(4)
)

// SPIR-V memory semantics masks.
const (
	SpvMemorySemanticsAcquireRelease  = uint32(8)
	SpvMemorySemanticsUniformMemory   = uint32(64)
	SpvMemorySemanticsWorkgroupMemory = uint32(256)
)

// SPIR-V image operand masks.
const (
	SpvImageOperandsNone       = uint32(0x0)
	SpvImageOperandsBiasMask   = uint32(0x1)
	SpvImageOperandsLodMask    = uint32(0x2)
	SpvImageOperandsGradMask   = uint32(0x4)
	SpvImageOperandsOffsetMask = uint32(0x10)
)

// SPIR-V Opcodes.
const (
	SpvOpNop                        = uint32(1)
	SpvOpSourceContinued            = uint32(2)
	SpvOpSource                     = uint32(3)
	SpvOpSourceExtension            = uint32(4)
	SpvOpName                       = uint32(5)
	SpvOpMemberName                 = uint32(6)
	SpvOpString                     = uint32(7)
	SpvOpLine                       = uint32(8)
	SpvOpExtension                  = uint32(10)
	SpvOpExtInstImport              = uint32(11)
	SpvOpExtInst                    = uint32(12)
	SpvOpMemoryModel                = uint32(14)
	SpvOpEntryPoint                 = uint32(15)
	SpvOpExecutionMode              = uint32(16)
	SpvOpCapability                 = uint32(17)
	SpvOpTypeVoid                   = uint32(19)
	SpvOpTypeBool                   = uint32(20)
	SpvOpTypeInt                    = uint32(21)
	SpvOpTypeFloat                  = uint32(22)
	SpvOpTypeVector                 = uint32(23)
	SpvOpTypeImage                  = uint32(25)
	SpvOpTypeSampler                = uint32(26)
	SpvOpTypeSampledImage           = uint32(27)
	SpvOpTypeArray                  = uint32(28)
	SpvOpTypeRuntimeArray           = uint32(29)
	SpvOpTypeStruct                 = uint32(30)
	SpvOpTypePointer                = uint32(32)
	SpvOpTypeFunction               = uint32(33)
	SpvOpConstantTrue               = uint32(41)
	SpvOpConstantFalse              = uint32(42)
	SpvOpConstant                   = uint32(43)
	SpvOpConstantComposite          = uint32(44)
	SpvOpConstantNull               = uint32(46)
	SpvOpVariable                   = uint32(59)
	SpvOpFunction                   = uint32(54)
	SpvOpFunctionEnd                = uint32(56)
	SpvOpImageTexelPointer          = uint32(60)
	SpvOpLoad                       = uint32(61)
	SpvOpStore                      = uint32(62)
	SpvOpAccessChain                = uint32(65)
	SpvOpPtrAccessChain             = uint32(67)
	SpvOpDecorate                   = uint32(71)
	SpvOpMemberDecorate             = uint32(72)
	SpvOpVectorShuffle              = uint32(79)
	SpvOpCompositeConstruct         = uint32(80)
	SpvOpCompositeExtract           = uint32(81)
	SpvOpSampledImage               = uint32(86)
	SpvOpImageSampleImplicitLod     = uint32(87)
	SpvOpImageSampleExplicitLod     = uint32(88)
	SpvOpImageSampleDrefImplicitLod = uint32(89)
	SpvOpImageSampleDrefExplicitLod = uint32(90)
	SpvOpImageFetch                 = uint32(95)
	SpvOpImageGather                = uint32(96)
	SpvOpImageDrefGather            = uint32(97)
	SpvOpImageRead                  = uint32(98)
	SpvOpImageWrite                 = uint32(99)
	SpvOpImage                      = uint32(100)
	SpvOpImageQuerySizeLod          = uint32(103)
	SpvOpImageQueryLod              = uint32(105)
	SpvOpImageQueryLevels           = uint32(106)
	SpvOpConvertFToU                = uint32(109)
	SpvOpConvertFToS                = uint32(110)
	SpvOpConvertSToF                = uint32(111)
	SpvOpConvertUToF                = uint32(112)
	SpvOpUConvert                   = uint32(113)
	SpvOpConvertUToPtr              = uint32(120)
	SpvOpBitcast                    = uint32(124)
	SpvOpFNegate                    = uint32(127)
	SpvOpIAdd                       = uint32(128)
	SpvOpFAdd                       = uint32(129)
	SpvOpISub                       = uint32(130)
	SpvOpFSub                       = uint32(131)
	SpvOpIMul                       = uint32(132)
	SpvOpFMul                       = uint32(133)
	SpvOpUDiv                       = uint32(134)
	SpvOpFDiv                       = uint32(136)
	SpvOpUMod                       = uint32(137)
	SpvOpIAddCarry                  = uint32(149)
	SpvOpISubBorrow                 = uint32(150)
	SpvOpUMulExtended               = uint32(151)
	SpvOpSMulExtended               = uint32(152)
	SpvOpIsNan                      = uint32(156)
	SpvOpLogicalOr                  = uint32(166)
	SpvOpLogicalAnd                 = uint32(167)
	SpvOpLogicalNot                 = uint32(168)
	SpvOpSelect                     = uint32(169)
	SpvOpIEqual                     = uint32(170)
	SpvOpINotEqual                  = uint32(171)
	SpvOpUGreaterThan               = uint32(172)
	SpvOpUGreaterThanEqual          = uint32(174)
	SpvOpULessThan                  = uint32(176)
	SpvOpSLessThan                  = uint32(177)
	SpvOpULessThanEqual             = uint32(178)
	SpvOpSLessThanEqual             = uint32(179)
	SpvOpFOrdEqual                  = uint32(180)
	SpvOpFUnordEqual                = uint32(181)
	SpvOpFOrdNotEqual               = uint32(182)
	SpvOpFUnordNotEqual             = uint32(183)
	SpvOpFOrdLessThan               = uint32(184)
	SpvOpFUnordLessThan             = uint32(185)
	SpvOpFOrdGreaterThan            = uint32(186)
	SpvOpFUnordGreaterThan          = uint32(187)
	SpvOpFOrdLessThanEqual          = uint32(188)
	SpvOpFUnordLessThanEqual        = uint32(189)
	SpvOpFOrdGreaterThanEqual       = uint32(190)
	SpvOpFUnordGreaterThanEqual     = uint32(191)
	SpvOpShiftRightLogical          = uint32(194)
	SpvOpShiftRightArithmetic       = uint32(195)
	SpvOpShiftLeftLogical           = uint32(196)
	SpvOpBitwiseOr                  = uint32(197)
	SpvOpBitwiseXor                 = uint32(198)
	SpvOpBitwiseAnd                 = uint32(199)
	SpvOpNot                        = uint32(200)
	SpvOpBitFieldInsert             = uint32(201)
	SpvOpBitFieldSExtract           = uint32(202)
	SpvOpBitFieldUExtract           = uint32(203)
	SpvOpBitReverse                 = uint32(204)
	SpvOpBitCount                   = uint32(205)
	SpvOpControlBarrier             = uint32(224)
	SpvOpMemoryBarrier              = uint32(225)
	SpvOpAtomicLoad                 = uint32(227)
	SpvOpAtomicStore                = uint32(228)
	SpvOpAtomicExchange             = uint32(229)
	SpvOpAtomicCompareExchange      = uint32(230)
	SpvOpAtomicIAdd                 = uint32(234)
	SpvOpAtomicISub                 = uint32(235)
	SpvOpAtomicSMin                 = uint32(236)
	SpvOpAtomicUMin                 = uint32(237)
	SpvOpAtomicSMax                 = uint32(238)
	SpvOpAtomicUMax                 = uint32(239)
	SpvOpAtomicAnd                  = uint32(240)
	SpvOpAtomicOr                   = uint32(241)
	SpvOpAtomicXor                  = uint32(242)
	SpvOpPhi                        = uint32(245)
	SpvOpLoopMerge                  = uint32(246)
	SpvOpSelectionMerge             = uint32(247)
	SpvOpLabel                      = uint32(248)
	SpvOpBranch                     = uint32(249)
	SpvOpBranchConditional          = uint32(250)
	SpvOpKill                       = uint32(252)
	SpvOpReturn                     = uint32(253)
	SpvOpUnreachable                = uint32(255)
	SpvOpNoLine                     = uint32(317)
	SpvOpModuleProcessed            = uint32(330)
	SpvOpGroupNonUniformBallot      = uint32(339)
	SpvOpGroupNonUniformShuffle     = uint32(345)
)
