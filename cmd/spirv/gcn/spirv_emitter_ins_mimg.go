package gcn

import (
	"fmt"
	"math/bits"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

// Image dimensions, in the order of the image table arrays.
const (
	imageDimension1D = iota
	imageDimension2D
	imageDimension3D
	imageDimension2DArray
	imageDimensionCount
)

const (
	DiscoveryMapBufferEntries = 65536
	DiscoveryMapBufferSize    = DiscoveryMapBufferEntries * 4
)

func EmitMIMG(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.MimgDetails)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	typeInt := ctx.GetId(BlockContextIdTypeInt)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeV2Int := ctx.GetId(BlockContextIdTypeV2Int)
	typeV3Int := ctx.GetId(BlockContextIdTypeV3Int)
	typeV2Float := ctx.GetId(BlockContextIdTypeV2Float)
	typeV3Float := ctx.GetId(BlockContextIdTypeV3Float)
	typeV4Float := ctx.GetId(BlockContextIdTypeV4Float)

	resourceType := extractResourceType(b, ctx, details)
	is1D := b.EmitIEqual(typeBool, resourceType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor1D))
	is3D := b.EmitIEqual(typeBool, resourceType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor3D))
	isCubeOrArray := b.EmitUGreaterThanEqual(typeBool, resourceType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeCubeOrArray))
	isCubeOrArray = b.EmitLogicalAnd(typeBool, isCubeOrArray,
		b.EmitINotEqual(typeBool, resourceType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor2DMsaa)))
	isCube := b.EmitIEqual(typeBool, resourceType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeCubeOrArray))

	binding, ok := ctx.StaticLayout[instr]
	if !ok {
		panic(fmt.Sprintf("static binding not found for instruction %v", instr))
	}
	indices := imageTableIndices(b, ctx, binding.BindingIndex, is1D, is3D, isCubeOrArray)
	switch details.Op {
	case gcnSpec.MimgOpGather4Lz, gcnSpec.MimgOpGather4LzO, gcnSpec.MimgOpGather4CLz, gcnSpec.MimgOpGather4CLzO:
		emitGather4Lz(b, details, ctx, indices, is1D, is3D, isCubeOrArray)
	case gcnSpec.MimgOpSample, gcnSpec.MimgOpSampleO, gcnSpec.MimgOpSampleLO, gcnSpec.MimgOpSampleLz, gcnSpec.MimgOpSampleB, gcnSpec.MimgOpSampleLzO, gcnSpec.MimgOpSampleC, gcnSpec.MimgOpSampleCLz, gcnSpec.MimgOpSampleCO, gcnSpec.MimgOpSampleCLzO, gcnSpec.MimgOpSampleL, gcnSpec.MimgOpSampleD, gcnSpec.MimgOpSampleCd:
		idStaticTextures1D := ctx.GetId(BlockContextIdStaticTextures1d)
		idStaticTextures2D := ctx.GetId(BlockContextIdStaticTextures2d)
		idStaticTextures3D := ctx.GetId(BlockContextIdStaticTextures3d)
		idStaticTextures2DArray := ctx.GetId(BlockContextIdStaticTextures2dArray)

		typeSampledImage1D := ctx.GetId(BlockContextIdTypeSampledImage1d)
		typeSampledImage2D := ctx.GetId(BlockContextIdTypeSampledImage2d)
		typeSampledImage3D := ctx.GetId(BlockContextIdTypeSampledImage3d)
		typeSampledImage2DArray := ctx.GetId(BlockContextIdTypeSampledImage2dArray)

		typePtrUniformSampledImage1D := ctx.GetId(BlockContextIdPtrUniformSampledImage1d)
		typePtrUniformSampledImage2D := ctx.GetId(BlockContextIdPtrUniformSampledImage2d)
		typePtrUniformSampledImage3D := ctx.GetId(BlockContextIdPtrUniformSampledImage3d)
		typePtrUniformSampledImage2DArray := ctx.GetId(BlockContextIdPtrUniformSampledImage2dArray)

		ptr1D := b.EmitAccessChain(typePtrUniformSampledImage1D, idStaticTextures1D, indices[imageDimension1D])
		sampledImage1D := b.EmitLoad(typeSampledImage1D, ptr1D)
		ptr2D := b.EmitAccessChain(typePtrUniformSampledImage2D, idStaticTextures2D, indices[imageDimension2D])
		sampledImage2D := b.EmitLoad(typeSampledImage2D, ptr2D)
		ptr3D := b.EmitAccessChain(typePtrUniformSampledImage3D, idStaticTextures3D, indices[imageDimension3D])
		sampledImage3D := b.EmitLoad(typeSampledImage3D, ptr3D)
		ptr2DArray := b.EmitAccessChain(typePtrUniformSampledImage2DArray, idStaticTextures2DArray, indices[imageDimension2DArray])
		sampledImage2DArray := b.EmitLoad(typeSampledImage2DArray, ptr2DArray)

		// Flags for our supported prefixes.
		isOffset := details.Op == gcnSpec.MimgOpSampleO || details.Op == gcnSpec.MimgOpSampleLO || details.Op == gcnSpec.MimgOpSampleLzO || details.Op == gcnSpec.MimgOpSampleCO || details.Op == gcnSpec.MimgOpSampleCLzO
		isBias := details.Op == gcnSpec.MimgOpSampleB
		isLz := details.Op == gcnSpec.MimgOpSampleLz || details.Op == gcnSpec.MimgOpSampleLzO || details.Op == gcnSpec.MimgOpSampleCLz || details.Op == gcnSpec.MimgOpSampleCLzO
		isLod := details.Op == gcnSpec.MimgOpSampleL || details.Op == gcnSpec.MimgOpSampleLO
		isPcf := details.Op == gcnSpec.MimgOpSampleC || details.Op == gcnSpec.MimgOpSampleCLz || details.Op == gcnSpec.MimgOpSampleCO || details.Op == gcnSpec.MimgOpSampleCLzO
		isGrad := details.Op == gcnSpec.MimgOpSampleD || details.Op == gcnSpec.MimgOpSampleCd
		vaddrOffset := uint32(0)

		// { offset } - send X, Y, Z integer offsets (packed into 1 dword) to offset XYZ address.
		var offsetX, offsetY, offsetZ SpirvId
		if isOffset {
			rawOffsetUint := ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset)
			vaddrOffset++

			// Extract 6-bit signed offsets: X=[5:0], Y=[13:8], Z=[21:16].
			rawOffsetInt := b.EmitBitcast(typeInt, rawOffsetUint)
			offsetX = b.EmitBitFieldSExtract(typeInt, rawOffsetInt, ctx.GetConstId(ConstIdUint0), b.EmitConstantUint(typeUint, 6))
			offsetY = b.EmitBitFieldSExtract(typeInt, rawOffsetInt, b.EmitConstantUint(typeUint, 8), b.EmitConstantUint(typeUint, 6))
			offsetZ = b.EmitBitFieldSExtract(typeInt, rawOffsetInt, b.EmitConstantUint(typeUint, 16), b.EmitConstantUint(typeUint, 6))
		}

		// { bias } - add this BIAS to the LOD TA computes.
		var bias SpirvId
		if isBias {
			bias = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset))
			vaddrOffset++
		}

		// { z-compare } - PCF.
		var zCompare SpirvId
		if isPcf {
			zCompare = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset))
			vaddrOffset++
		}

		// { body } - coordinates from remaining VGPRs.
		coordX, coordY, coordZ := ctx.GetConstId(ConstIdFloat0), ctx.GetConstId(ConstIdFloat0), ctx.GetConstId(ConstIdFloat0)
		if !isGrad {
			coordX = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset))
			coordY = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset+1))
			coordZ = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset+2))
		}

		coord1D := coordX
		coord2D := b.EmitCompositeConstruct(typeV2Float, coordX, coordY)
		coord3D := b.EmitCompositeConstruct(typeV3Float, coordX, coordY, coordZ)
		coord2DArray := cubeFaceCoord(b, ctx, coord3D, isCube)

		// Image sample.
		resVec4 := EmitResourceTypeSwitch(b, typeV4Float, is1D, is3D, isCubeOrArray,
			sampledImage1D, sampledImage2D, sampledImage3D, sampledImage2DArray,
			coord1D, coord2D, coord3D, coord2DArray,
			func(imageId, coord SpirvId, resType int) SpirvId {
				// { lod } - the explicit LOD follows the coordinates.
				var userLod SpirvId
				if isLod {
					numCoords := uint32(3)
					switch resType {
					case ResType1D:
						numCoords = 1
					case ResType2D:
						numCoords = 2
					}
					userLod = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset+numCoords))
				}
				var gradientX, gradientY SpirvId
				if isGrad {
					// Both _D and _CD supply gradients before the coordinates.
					// Array layers are coordinates, but have no gradient component.
					dimensions := uint32(2)
					vectorType := typeV2Float
					if resType == ResType1D {
						dimensions = 1
					} else if resType == ResType3D {
						dimensions = 3
						vectorType = typeV3Float
					}
					loadVector := func(offset uint32, count uint32, resultType SpirvId) SpirvId {
						components := make([]SpirvId, count)
						for i := range components {
							components[i] = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+vaddrOffset+offset+uint32(i)))
						}
						if count == 1 {
							return components[0]
						}
						return b.EmitCompositeConstruct(resultType, components...)
					}
					gradientX = loadVector(0, dimensions, vectorType)
					gradientY = loadVector(dimensions, dimensions, vectorType)
					coordinateCount := dimensions
					if resType == ResType2DArray {
						coordinateCount = 3
						vectorType = typeV3Float
					}
					coord = loadVector(dimensions*2, coordinateCount, vectorType)
					if resType == ResType2DArray {
						coord = cubeFaceCoord(b, ctx, coord, isCube)
					}
				}

				// Manually apply the offset to the coordinates before sampling.
				if isOffset {
					// Convert the extracted integer offsets into floats for math.
					var offsetFloat SpirvId
					switch resType {
					case ResType1D:
						offsetFloat = b.EmitConvertSToF(typeFloat, offsetX)
					case ResType2D, ResType2DArray:
						offsetFloat = b.EmitConvertSToF(typeV2Float, b.EmitCompositeConstruct(typeV2Int, offsetX, offsetY))
					case ResType3D:
						offsetFloat = b.EmitConvertSToF(typeV3Float, b.EmitCompositeConstruct(typeV3Int, offsetX, offsetY, offsetZ))
					}

					if details.Unorm {
						// Coordinates are already in absolute texels (e.g., 0 to 1024).
						// We can just add the float offset directly to the UVs.
						switch resType {
						case ResType1D:
							coord = b.EmitFAdd(typeFloat, coord, offsetFloat)
						case ResType2D:
							coord = b.EmitFAdd(typeV2Float, coord, offsetFloat)
						case ResType3D:
							coord = b.EmitFAdd(typeV3Float, coord, offsetFloat)
						case ResType2DArray:
							// coord is V3 (U, V, Layer). We only add the offset to U and V.
							coordU := b.EmitCompositeExtract(typeFloat, coord, 0)
							coordV := b.EmitCompositeExtract(typeFloat, coord, 1)
							coordLayer := b.EmitCompositeExtract(typeFloat, coord, 2)

							coordUV := b.EmitCompositeConstruct(typeV2Float, coordU, coordV)
							coordUV = b.EmitFAdd(typeV2Float, coordUV, offsetFloat)

							coord = b.EmitCompositeConstruct(typeV3Float,
								b.EmitCompositeExtract(typeFloat, coordUV, 0),
								b.EmitCompositeExtract(typeFloat, coordUV, 1),
								coordLayer)
						}
					} else {
						// Coordinates are 0.0 to 1.0. We must divide the texel offset by the
						// texture dimensions at the evaluated LOD to convert it into normalized space.
						var lodInt SpirvId
						if isLz {
							// If it's an explicit LOD-zero instruction, we don't need to query LOD.
							lodInt = ctx.GetConstId(ConstIdUint0)
						} else if isLod {
							// Offsets are in texels of the explicitly selected mip.
							lodInt = b.EmitConvertFToS(typeInt, userLod)
						} else {
							// Prepare coordinate for OpImageQueryLod (strips array layer for 2DArray if needed).
							queryCoord := coord
							if resType == ResType2DArray {
								coordU := b.EmitCompositeExtract(typeFloat, coord, 0)
								coordV := b.EmitCompositeExtract(typeFloat, coord, 1)
								queryCoord = b.EmitCompositeConstruct(typeV2Float, coordU, coordV)
							}

							// OpImageQueryLod returns a vec2 where Y (component 1) is the implicit LOD.
							lodResult := b.EmitImageQueryLod(typeV2Float, imageId, queryCoord)
							implicitLodFloat := b.EmitCompositeExtract(typeFloat, lodResult, 1)

							// Cast the float LOD to an integer LOD for size querying.
							lodInt = b.EmitConvertFToS(typeInt, implicitLodFloat)
						}

						// Query texture dimensions at the computed LOD and normalize the offset.
						switch resType {
						case ResType1D:
							img := b.EmitImage(ctx.GetId(BlockContextIdTypeImage1d), imageId)
							sizeInt := b.EmitImageQuerySizeLod(typeInt, img, lodInt)
							sizeFloat := b.EmitConvertSToF(typeFloat, sizeInt)

							normOffset := b.EmitFDiv(typeFloat, offsetFloat, sizeFloat)
							coord = b.EmitFAdd(typeFloat, coord, normOffset)

						case ResType2D:
							img := b.EmitImage(ctx.GetId(BlockContextIdTypeImage2d), imageId)
							sizeInt := b.EmitImageQuerySizeLod(typeV2Int, img, lodInt)
							sizeFloat := b.EmitConvertSToF(typeV2Float, sizeInt)

							normOffset := b.EmitFDiv(typeV2Float, offsetFloat, sizeFloat)
							coord = b.EmitFAdd(typeV2Float, coord, normOffset)

						case ResType3D:
							img := b.EmitImage(ctx.GetId(BlockContextIdTypeImage3d), imageId)
							sizeInt := b.EmitImageQuerySizeLod(typeV3Int, img, lodInt)
							sizeFloat := b.EmitConvertSToF(typeV3Float, sizeInt)

							normOffset := b.EmitFDiv(typeV3Float, offsetFloat, sizeFloat)
							coord = b.EmitFAdd(typeV3Float, coord, normOffset)

						case ResType2DArray:
							img := b.EmitImage(ctx.GetId(BlockContextIdTypeImage2dArray), imageId)
							sizeInt := b.EmitImageQuerySizeLod(typeV3Int, img, lodInt) // Returns (W, H, Layers)

							// Extract only W and H for the offset normalization.
							sizeV2Int := b.EmitVectorShuffle(typeV2Int, sizeInt, sizeInt, 0, 1)
							sizeFloat := b.EmitConvertSToF(typeV2Float, sizeV2Int)
							normOffset := b.EmitFDiv(typeV2Float, offsetFloat, sizeFloat)

							// Add normalized offset to U and V, preserve Layer.
							coordU := b.EmitCompositeExtract(typeFloat, coord, 0)
							coordV := b.EmitCompositeExtract(typeFloat, coord, 1)
							coordLayer := b.EmitCompositeExtract(typeFloat, coord, 2)

							coordUV := b.EmitCompositeConstruct(typeV2Float, coordU, coordV)
							coordUV = b.EmitFAdd(typeV2Float, coordUV, normOffset)

							coord = b.EmitCompositeConstruct(typeV3Float,
								b.EmitCompositeExtract(typeFloat, coordUV, 0),
								b.EmitCompositeExtract(typeFloat, coordUV, 1),
								coordLayer)
						}
					}
				}

				// Build SPIR-V operands.
				mask := uint32(0)
				var args []SpirvId
				if isGrad {
					mask |= spec.SpvImageOperandsGradMask
					args = append(args, gradientX, gradientY)
				}
				if isBias {
					mask |= spec.SpvImageOperandsBiasMask
					args = append(args, bias)
				}
				if isLz {
					mask |= spec.SpvImageOperandsLodMask
					args = append(args, ctx.GetConstId(ConstIdFloat0))
				}
				if isLod {
					mask |= spec.SpvImageOperandsLodMask
					args = append(args, userLod)
				}

				if isPcf {
					if resType == ResType3D {
						// Vulkan forbids OpImageSampleDref* on 3D images.
						// Since PCF on 3D images is technically invalid/undefined, we just return 0 to bypass validation errors.
						zero := ctx.GetConstId(ConstIdFloat0)
						return b.EmitCompositeConstruct(typeV4Float, zero, zero, zero, zero)
					}

					var sampledVal SpirvId
					if !isLz && !isLod && ctx.Stage == gcn.GcnShaderStageFragment {
						if mask == 0 {
							sampledVal = b.EmitImageSampleDrefImplicitLod(typeFloat, imageId, coord, zCompare)
						} else {
							sampledVal = b.EmitImageSampleDrefImplicitLodOperands(typeFloat, imageId, coord, zCompare, mask, args...)
						}
					} else {
						if mask == 0 {
							sampledVal = b.EmitImageSampleDrefExplicitLod(typeFloat, imageId, coord, zCompare, ctx.GetConstId(ConstIdFloat0))
						} else {
							sampledVal = b.EmitImageSampleDrefExplicitLodOperands(typeFloat, imageId, coord, zCompare, mask, args...)
						}
					}

					// Replicate scalar depth comparison result to V4Float (R, R, R, 1.0).
					return b.EmitCompositeConstruct(typeV4Float, sampledVal, sampledVal, sampledVal, ctx.GetConstId(ConstIdFloat1))
				}

				// If no explicit lod is given; rely on ImplicitLod (only valid in Fragment stages).
				if !isLz && !isLod && !isGrad && ctx.Stage == gcn.GcnShaderStageFragment {
					if mask == 0 {
						return b.EmitImageSampleImplicitLod(typeV4Float, imageId, coord)
					}
					return b.EmitImageSampleImplicitLodOperands(typeV4Float, imageId, coord, mask, args...)
				}

				// Explicit lod path (Compute/Vertex stages or explicit _LZ).
				if mask == 0 {
					// Fallback just in case we didn't have _LZ or bias.
					return b.EmitImageSampleExplicitLod(typeV4Float, imageId, coord, ctx.GetConstId(ConstIdFloat0))
				}

				return b.EmitImageSampleExplicitLodOperands(typeV4Float, imageId, coord, mask, args...)
			},
		)

		// Write results back to VGPRs based on dmask.
		vgprOffset := uint32(0)
		for i := range uint32(4) {
			if (details.Dmask>>i)&1 == 1 {
				val := b.EmitCompositeExtract(typeFloat, resVec4, i)
				ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdata+vgprOffset, b.EmitBitcast(typeUint, val))
				vgprOffset++
			}
		}
	case gcnSpec.MimgOpLoad, gcnSpec.MimgOpLoadMip:
		idStaticTextures1D := ctx.GetId(BlockContextIdStaticTextures1d)
		idStaticTextures2D := ctx.GetId(BlockContextIdStaticTextures2d)
		idStaticTextures3D := ctx.GetId(BlockContextIdStaticTextures3d)
		idStaticTextures2DArray := ctx.GetId(BlockContextIdStaticTextures2dArray)

		typeSampledImage1D := ctx.GetId(BlockContextIdTypeSampledImage1d)
		typeSampledImage2D := ctx.GetId(BlockContextIdTypeSampledImage2d)
		typeSampledImage3D := ctx.GetId(BlockContextIdTypeSampledImage3d)
		typeSampledImage2DArray := ctx.GetId(BlockContextIdTypeSampledImage2dArray)

		typePtrUniformSampledImage1D := ctx.GetId(BlockContextIdPtrUniformSampledImage1d)
		typePtrUniformSampledImage2D := ctx.GetId(BlockContextIdPtrUniformSampledImage2d)
		typePtrUniformSampledImage3D := ctx.GetId(BlockContextIdPtrUniformSampledImage3d)
		typePtrUniformSampledImage2DArray := ctx.GetId(BlockContextIdPtrUniformSampledImage2dArray)

		typeImage1D := ctx.GetId(BlockContextIdTypeImage1d)
		typeImage2D := ctx.GetId(BlockContextIdTypeImage2d)
		typeImage3D := ctx.GetId(BlockContextIdTypeImage3d)
		typeImage2DArray := ctx.GetId(BlockContextIdTypeImage2dArray)

		ptr1D := b.EmitAccessChain(typePtrUniformSampledImage1D, idStaticTextures1D, indices[imageDimension1D])
		image1D := b.EmitImage(typeImage1D, b.EmitLoad(typeSampledImage1D, ptr1D))

		ptr2D := b.EmitAccessChain(typePtrUniformSampledImage2D, idStaticTextures2D, indices[imageDimension2D])
		image2D := b.EmitImage(typeImage2D, b.EmitLoad(typeSampledImage2D, ptr2D))

		ptr3D := b.EmitAccessChain(typePtrUniformSampledImage3D, idStaticTextures3D, indices[imageDimension3D])
		image3D := b.EmitImage(typeImage3D, b.EmitLoad(typeSampledImage3D, ptr3D))

		ptr2DArray := b.EmitAccessChain(typePtrUniformSampledImage2DArray, idStaticTextures2DArray, indices[imageDimension2DArray])
		image2DArray := b.EmitImage(typeImage2DArray, b.EmitLoad(typeSampledImage2DArray, ptr2DArray))

		// Coordinates from VGPRs.
		coordX := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr))
		coordY := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+1))
		coordZ := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+2))
		coordW := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+3))

		coord1D := coordX
		coord2D := b.EmitCompositeConstruct(typeV2Int, coordX, coordY)
		coord3D := b.EmitCompositeConstruct(typeV3Int, coordX, coordY, coordZ)
		coord2DArray := coord3D

		// Image fetch.
		resVec4 := EmitResourceTypeSwitch(b, typeV4Float, is1D, is3D, isCubeOrArray,
			image1D, image2D, image3D, image2DArray,
			coord1D, coord2D, coord3D, coord2DArray,
			func(imageId, coord SpirvId, resType int) SpirvId {
				if details.Op == gcnSpec.MimgOpLoad {
					lod := b.EmitBitcast(typeInt, ctx.GetConstId(ConstIdUint0))
					return b.EmitImageFetch(typeV4Float, imageId, coord, spec.SpvImageOperandsLodMask, lod)
				}

				var lod SpirvId
				switch resType {
				case ResType1D:
					lod = coordY
				case ResType2D:
					lod = coordZ
				default: // 3D and 2DArray.
					lod = coordW
				}
				return b.EmitImageFetch(typeV4Float, imageId, coord, spec.SpvImageOperandsLodMask, lod)
			},
		)
		// ctx.EmitDebugPrintfLane(b, 0, "MimgOpLoadMip vk_idx=%d coord=%v2d lod=%d res=%v4f\n", vulkanIndex, coordinates, lod, resVec4)

		// Write results back to VGPRs based on dmask.
		vgprOffset := uint32(0)
		for i := range uint32(4) {
			if (details.Dmask>>i)&1 == 1 {
				val := b.EmitCompositeExtract(typeFloat, resVec4, i)
				ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdata+vgprOffset, b.EmitBitcast(typeUint, val))
				vgprOffset++
			}
		}
	case gcnSpec.MimgOpStore, gcnSpec.MimgOpStoreMip:
		idStaticStorageTextures1D := ctx.GetId(BlockContextIdStaticStorageTextures1d)
		idStaticStorageTextures2D := ctx.GetId(BlockContextIdStaticStorageTextures2d)
		idStaticStorageTextures3D := ctx.GetId(BlockContextIdStaticStorageTextures3d)
		idStaticStorageTextures2DArray := ctx.GetId(BlockContextIdStaticStorageTextures2dArray)

		typeStorageImage1D := ctx.GetId(BlockContextIdTypeStorageImage1d)
		typeStorageImage2D := ctx.GetId(BlockContextIdTypeStorageImage2d)
		typeStorageImage3D := ctx.GetId(BlockContextIdTypeStorageImage3d)
		typeStorageImage2DArray := ctx.GetId(BlockContextIdTypeStorageImage2dArray)

		typePtrUniformStorageImage1D := ctx.GetId(BlockContextIdPtrUniformStorageImage1d)
		typePtrUniformStorageImage2D := ctx.GetId(BlockContextIdPtrUniformStorageImage2d)
		typePtrUniformStorageImage3D := ctx.GetId(BlockContextIdPtrUniformStorageImage3d)
		typePtrUniformStorageImage2DArray := ctx.GetId(BlockContextIdPtrUniformStorageImage2dArray)

		ptr1D := b.EmitAccessChain(typePtrUniformStorageImage1D, idStaticStorageTextures1D, indices[imageDimension1D])
		storageImage1D := b.EmitLoad(typeStorageImage1D, ptr1D)
		ptr2D := b.EmitAccessChain(typePtrUniformStorageImage2D, idStaticStorageTextures2D, indices[imageDimension2D])
		storageImage2D := b.EmitLoad(typeStorageImage2D, ptr2D)
		ptr3D := b.EmitAccessChain(typePtrUniformStorageImage3D, idStaticStorageTextures3D, indices[imageDimension3D])
		storageImage3D := b.EmitLoad(typeStorageImage3D, ptr3D)
		ptr2DArray := b.EmitAccessChain(typePtrUniformStorageImage2DArray, idStaticStorageTextures2DArray, indices[imageDimension2DArray])
		storageImage2DArray := b.EmitLoad(typeStorageImage2DArray, ptr2DArray)

		// Coordinates from VGPRs (X, Y).
		coordX := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr))
		coordY := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+1))
		coordZ := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+2))
		coordW := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+3))

		coord1D := coordX
		coord2D := b.EmitCompositeConstruct(typeV2Int, coordX, coordY)
		coord3D := b.EmitCompositeConstruct(typeV3Int, coordX, coordY, coordZ)
		coord2DArray := coord3D

		// Data to store from VGPRs.
		dataParts := make([]SpirvId, 4)
		vgprOffset := uint32(0)
		for i := range uint32(4) {
			if (details.Dmask>>i)&1 == 1 {
				dataParts[i] = b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vdata+vgprOffset))
				vgprOffset++
			} else {
				if i == 3 {
					dataParts[i] = ctx.GetConstId(ConstIdFloat1)
				} else {
					dataParts[i] = ctx.GetConstId(ConstIdFloat0)
				}
			}
		}
		dataParts[0], dataParts[2] = storageRedBlueSwap(b, ctx, binding.BindingIndex, dataParts[0], dataParts[2])
		texel := b.EmitCompositeConstruct(typeV4Float, dataParts...)

		// Image write.
		// Inactive lanes keep their old coordinates and data. Letting them
		// store can overwrite valid texels elsewhere in the image.
		storeLabel := b.AllocId()
		mergeLabel := b.AllocId()
		isActive := ctx.IsExecLaneActive(b)
		b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
		b.EmitBranchConditional(isActive, storeLabel, mergeLabel)
		b.EmitLabel(storeLabel)
		EmitResourceTypeSwitch(b, 0, is1D, is3D, isCubeOrArray,
			storageImage1D, storageImage2D, storageImage3D, storageImage2DArray,
			coord1D, coord2D, coord3D, coord2DArray,
			func(imageId, coord SpirvId, resType int) SpirvId {
				if details.Op == gcnSpec.MimgOpStore {
					b.EmitImageWrite(imageId, coord, texel)
					return 0
				}
				emitStoreMipWrite(b, ctx, imageId, coord, texel, storeMipLod(resType, coordY, coordZ, coordW))

				return 0
			},
		)
		b.EmitBranch(mergeLabel)
		b.EmitLabel(mergeLabel)
	case gcnSpec.MimgOpAtomicAdd, gcnSpec.MimgOpAtomicUmin:
		// Atomics read the storage bindings through their R32ui views, and
		// OpImageTexelPointer takes a pointer to the image, not a loaded image.
		idStaticAtomicTextures1D := ctx.GetId(BlockContextIdStaticAtomicTextures1d)
		idStaticAtomicTextures2D := ctx.GetId(BlockContextIdStaticAtomicTextures2d)
		idStaticAtomicTextures3D := ctx.GetId(BlockContextIdStaticAtomicTextures3d)
		idStaticAtomicTextures2DArray := ctx.GetId(BlockContextIdStaticAtomicTextures2dArray)
		storageImage1D := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrUniformAtomicImage1d), idStaticAtomicTextures1D, indices[imageDimension1D])
		storageImage2D := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrUniformAtomicImage2d), idStaticAtomicTextures2D, indices[imageDimension2D])
		storageImage3D := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrUniformAtomicImage3d), idStaticAtomicTextures3D, indices[imageDimension3D])
		storageImage2DArray := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrUniformAtomicImage2dArray), idStaticAtomicTextures2DArray, indices[imageDimension2DArray])

		// Coordinates from VGPRs (X, Y).
		coordX := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr))
		coordY := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+1))
		coordZ := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+2))

		coord1D := coordX
		coord2D := b.EmitCompositeConstruct(typeV2Int, coordX, coordY)
		coord3D := b.EmitCompositeConstruct(typeV3Int, coordX, coordY, coordZ)
		coord2DArray := coord3D

		// Data to store from VGPRs (one uint for atomic add/umin).
		data := ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vdata)

		// Image atomic.
		scope := ctx.GetConstId(ConstIdScopeDevice)
		semantics := ctx.GetConstId(ConstIdMemorySemanticsAtomicImage)
		typePtrImageUint := ctx.GetId(BlockContextIdPtrImageUint)
		sample := ctx.GetConstId(ConstIdUint0)

		res := EmitResourceTypeSwitch(b, typeUint, is1D, is3D, isCubeOrArray,
			storageImage1D, storageImage2D, storageImage3D, storageImage2DArray,
			coord1D, coord2D, coord3D, coord2DArray,
			func(imageId, coord SpirvId, resType int) SpirvId {
				texelPtr := b.EmitImageTexelPointer(typePtrImageUint, imageId, coord, sample)
				switch details.Op {
				case gcnSpec.MimgOpAtomicAdd:
					return b.EmitAtomicIAdd(typeUint, texelPtr, scope, semantics, data)
				case gcnSpec.MimgOpAtomicUmin:
					return b.EmitAtomicUMin(typeUint, texelPtr, scope, semantics, data)
				}

				panic("unknown op")
			},
		)

		if details.Glc {
			ctx.StoreRegisterPointer(b, gcnSpec.OpVgpr0+details.Vdata, res)
		}
	case gcnSpec.MimgOpGetResinfo:
		emitGetResinfo(b, details, ctx, indices, is1D, is3D, isCubeOrArray)
	case gcnSpec.MimgOpGetLod:
		idStaticTextures1D := ctx.GetId(BlockContextIdStaticTextures1d)
		idStaticTextures2D := ctx.GetId(BlockContextIdStaticTextures2d)
		idStaticTextures3D := ctx.GetId(BlockContextIdStaticTextures3d)
		idStaticTextures2DArray := ctx.GetId(BlockContextIdStaticTextures2dArray)

		typeSampledImage1D := ctx.GetId(BlockContextIdTypeSampledImage1d)
		typeSampledImage2D := ctx.GetId(BlockContextIdTypeSampledImage2d)
		typeSampledImage3D := ctx.GetId(BlockContextIdTypeSampledImage3d)
		typeSampledImage2DArray := ctx.GetId(BlockContextIdTypeSampledImage2dArray)

		typePtrUniformSampledImage1D := ctx.GetId(BlockContextIdPtrUniformSampledImage1d)
		typePtrUniformSampledImage2D := ctx.GetId(BlockContextIdPtrUniformSampledImage2d)
		typePtrUniformSampledImage3D := ctx.GetId(BlockContextIdPtrUniformSampledImage3d)
		typePtrUniformSampledImage2DArray := ctx.GetId(BlockContextIdPtrUniformSampledImage2dArray)

		ptr1D := b.EmitAccessChain(typePtrUniformSampledImage1D, idStaticTextures1D, indices[imageDimension1D])
		sampledImage1D := b.EmitLoad(typeSampledImage1D, ptr1D)
		ptr2D := b.EmitAccessChain(typePtrUniformSampledImage2D, idStaticTextures2D, indices[imageDimension2D])
		sampledImage2D := b.EmitLoad(typeSampledImage2D, ptr2D)
		ptr3D := b.EmitAccessChain(typePtrUniformSampledImage3D, idStaticTextures3D, indices[imageDimension3D])
		sampledImage3D := b.EmitLoad(typeSampledImage3D, ptr3D)
		ptr2DArray := b.EmitAccessChain(typePtrUniformSampledImage2DArray, idStaticTextures2DArray, indices[imageDimension2DArray])
		sampledImage2DArray := b.EmitLoad(typeSampledImage2DArray, ptr2DArray)

		// { body } - coordinates from VGPRs.
		coordX := b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr))
		coordY := b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+1))
		coordZ := b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr+2))

		coord1D := coordX
		coord2D := b.EmitCompositeConstruct(typeV2Float, coordX, coordY)
		coord3D := b.EmitCompositeConstruct(typeV3Float, coordX, coordY, coordZ)
		coord2DArray := cubeFaceCoord(b, ctx, coord3D, isCube)

		// Query LOD.
		resVec2 := EmitResourceTypeSwitch(b, typeV2Float, is1D, is3D, isCubeOrArray,
			sampledImage1D, sampledImage2D, sampledImage3D, sampledImage2DArray,
			coord1D, coord2D, coord3D, coord2DArray,
			func(imageId, coord SpirvId, resType int) SpirvId {
				queryCoord := coord
				if resType == ResType2DArray {
					coordU := b.EmitCompositeExtract(typeFloat, coord, 0)
					coordV := b.EmitCompositeExtract(typeFloat, coord, 1)
					queryCoord = b.EmitCompositeConstruct(typeV2Float, coordU, coordV)
				}

				// OpImageQueryLod returns a vec2 where X is clamped/accessed LOD, Y is raw LOD.
				return b.EmitImageQueryLod(typeV2Float, imageId, queryCoord)
			},
		)

		// Write results back to VGPRs based on dmask.
		// Dmask bit 0 = clamped/accessed LOD (resVec2.x).
		// Dmask bit 1 = raw/unclamped computed LOD (resVec2.y).
		vgprOffset := uint32(0)
		for i := range uint32(2) {
			if (details.Dmask>>i)&1 == 1 {
				val := b.EmitCompositeExtract(typeFloat, resVec2, i)
				ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdata+vgprOffset, b.EmitBitcast(typeUint, val))
				vgprOffset++
			}
		}
	default:
		panic(fmt.Sprintf("unknown mimg op %s", gcnSpec.Mnemotics[gcnSpec.EncMIMG][details.Op]))
	}
}

const (
	ResType1D = iota
	ResType2D
	ResType3D
	ResType2DArray
)

// EmitResourceTypeSwitch generates structured control flow to switch based on the GCN resource type.
// The handler closure is called inside each specific basic block.
// If resultType is not 0, it merges the returned IDs using OpPhi and returns the final result.
func EmitResourceTypeSwitch(
	b *SpvBuilder,
	resultType SpirvId,
	is1D, is3D, isCubeOrArray SpirvId,
	image1D, image2D, image3D, image2DArray SpirvId,
	coord1D, coord2D, coord3D, coord2DArray SpirvId,
	handler func(imageId, coord SpirvId, resType int) SpirvId,
) SpirvId {
	mergeBlock1D := b.AllocId()
	mergeBlock3D := b.AllocId()
	mergeBlockArray := b.AllocId()

	block1D := b.AllocId()
	blockNot1D := b.AllocId()
	block3D := b.AllocId()
	blockNot3D := b.AllocId()
	block2DArray := b.AllocId()
	block2D := b.AllocId()

	var res1D, res2D, res3D, res2DArray SpirvId

	// Outer selection (is1D).
	b.EmitSelectionMerge(mergeBlock1D, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(is1D, block1D, blockNot1D)

	// 1D true.
	b.EmitLabel(block1D)
	res1D = handler(image1D, coord1D, ResType1D)
	b.EmitBranch(mergeBlock1D)

	// 1D false.
	b.EmitLabel(blockNot1D)
	b.EmitSelectionMerge(mergeBlock3D, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(is3D, block3D, blockNot3D)

	// 3D true.
	b.EmitLabel(block3D)
	res3D = handler(image3D, coord3D, ResType3D)
	b.EmitBranch(mergeBlock3D)

	// 3D false.
	b.EmitLabel(blockNot3D)
	b.EmitSelectionMerge(mergeBlockArray, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(isCubeOrArray, block2DArray, block2D)

	// Array true.
	b.EmitLabel(block2DArray)
	res2DArray = handler(image2DArray, coord2DArray, ResType2DArray)
	b.EmitBranch(mergeBlockArray)

	// Array false (2D).
	b.EmitLabel(block2D)
	res2D = handler(image2D, coord2D, ResType2D)
	b.EmitBranch(mergeBlockArray)

	// Merge blocks and Phis.
	b.EmitLabel(mergeBlockArray)
	var resArray SpirvId
	if resultType != 0 {
		resArray = b.EmitPhi(resultType, res2DArray, block2DArray, res2D, block2D)
	}
	b.EmitBranch(mergeBlock3D)

	b.EmitLabel(mergeBlock3D)
	var res3DMerge SpirvId
	if resultType != 0 {
		res3DMerge = b.EmitPhi(resultType, res3D, block3D, resArray, mergeBlockArray)
	}
	b.EmitBranch(mergeBlock1D)

	b.EmitLabel(mergeBlock1D)
	if resultType != 0 {
		return b.EmitPhi(resultType, res1D, block1D, res3DMerge, mergeBlock3D)
	}
	return 0
}

func extractResourceType(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.MimgDetails) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)

	dw2 := ctx.GetGcnSgprId(b, details.Srsrc*4+2)
	dw3 := ctx.GetGcnSgprId(b, details.Srsrc*4+3)
	dw4 := ctx.GetGcnSgprId(b, details.Srsrc*4+4)

	resType := b.EmitBitwiseAnd(typeUint, b.EmitShiftRightLogical(typeUint, dw3, b.EmitConstantUint(typeUint, 28)), b.EmitConstantUint(typeUint, 0xF))

	// Temporary special handling for buffers.
	isBuffer := b.EmitIEqual(typeBool, resType, b.EmitConstantUint(typeUint, gcn.GcnImageTypeBuffer))
	depth := b.EmitIAdd(typeUint, b.EmitBitwiseAnd(typeUint, dw4, b.EmitConstantUint(typeUint, 0x1FFF)), b.EmitConstantUint(typeUint, 1))
	height := b.EmitIAdd(typeUint, b.EmitBitwiseAnd(typeUint, b.EmitShiftRightLogical(typeUint, dw2, b.EmitConstantUint(typeUint, 14)), b.EmitConstantUint(typeUint, 0x3FFF)), b.EmitConstantUint(typeUint, 1))
	is3D := b.EmitUGreaterThan(typeBool, depth, b.EmitConstantUint(typeUint, 1))
	is2D := b.EmitUGreaterThan(typeBool, height, b.EmitConstantUint(typeUint, 1))
	inferredType := b.EmitSelect(
		typeUint, is3D,
		b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor3D),
		b.EmitSelect(typeUint, is2D, b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor2D), b.EmitConstantUint(typeUint, gcn.GcnImageTypeColor1D)),
	)

	return b.EmitSelect(typeUint, isBuffer, inferredType, resType)
}

// emitGather4Lz emits the LZ gather4 family, which returns one component of four
// base-mip texels and may first offset the footprint or depth-compare each texel.
func emitGather4Lz(b *SpvBuilder, details *gcnSpec.MimgDetails, ctx *SpirvBlockContext, indices [imageDimensionCount]SpirvId, is1D, is3D, isCubeOrArray SpirvId) {
	if bits.OnesCount32(details.Dmask) != 1 {
		panic(fmt.Sprintf("gather4 requires one component in dmask: 0x%X", details.Dmask))
	}
	typeInt := ctx.GetId(BlockContextIdTypeInt)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeV2Int := ctx.GetId(BlockContextIdTypeV2Int)
	typeV3Int := ctx.GetId(BlockContextIdTypeV3Int)
	typeV2Float := ctx.GetId(BlockContextIdTypeV2Float)
	typeV3Float := ctx.GetId(BlockContextIdTypeV3Float)
	typeV4Float := ctx.GetId(BlockContextIdTypeV4Float)
	isOffset := details.Op == gcnSpec.MimgOpGather4LzO || details.Op == gcnSpec.MimgOpGather4CLzO
	isCompare := details.Op == gcnSpec.MimgOpGather4CLz || details.Op == gcnSpec.MimgOpGather4CLzO

	// Address VGPRs are ordered offset, z-compare, then the coordinates.
	vaddr := details.Vaddr
	loadAddress := func() SpirvId {
		value := ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+vaddr)
		vaddr++
		return value
	}
	var offset, dref SpirvId
	if isOffset {
		// Signed 6-bit texel offsets for X and Y live in bits [5:0] and [13:8].
		raw := b.EmitBitcast(typeInt, loadAddress())
		width := b.EmitConstantUint(typeUint, 6)
		offsetX := b.EmitBitFieldSExtract(typeInt, raw, ctx.GetConstId(ConstIdUint0), width)
		offsetY := b.EmitBitFieldSExtract(typeInt, raw, b.EmitConstantUint(typeUint, 8), width)
		offset = b.EmitConvertSToF(typeV2Float, b.EmitCompositeConstruct(typeV2Int, offsetX, offsetY))
	}
	if isCompare {
		dref = b.EmitBitcast(typeFloat, loadAddress())
	}
	u := b.EmitBitcast(typeFloat, loadAddress())
	v := b.EmitBitcast(typeFloat, loadAddress())
	layer := b.EmitBitcast(typeFloat, loadAddress())

	// Gather reads the view's base mip, matching GCN's LZ variants.
	loadImage := func(pointerType, variable, imageType, index SpirvId) SpirvId {
		pointer := b.EmitAccessChain(pointerType, variable, index)
		return b.EmitLoad(imageType, pointer)
	}
	image2D := loadImage(ctx.GetId(BlockContextIdPtrUniformSampledImage2d), ctx.GetId(BlockContextIdStaticTextures2d), ctx.GetId(BlockContextIdTypeSampledImage2d), indices[imageDimension2D])
	imageArray := loadImage(ctx.GetId(BlockContextIdPtrUniformSampledImage2dArray), ctx.GetId(BlockContextIdStaticTextures2dArray), ctx.GetId(BlockContextIdTypeSampledImage2dArray), indices[imageDimension2DArray])
	component := b.EmitConstantUint(typeUint, uint32(bits.TrailingZeros32(details.Dmask)))
	gather := func(image, coordinate SpirvId) SpirvId {
		if isCompare {
			return b.EmitImageDrefGather(typeV4Float, image, coordinate, dref)
		}

		return b.EmitImageGather(typeV4Float, image, coordinate, component)
	}

	// Offsets shift the whole footprint by whole texels of the base mip.
	shiftUV := func(image, imageType, sizeType SpirvId) (SpirvId, SpirvId) {
		if !isOffset {
			return u, v
		}
		delta := offset
		if !details.Unorm {
			size := b.EmitImageQuerySizeLod(sizeType, b.EmitImage(imageType, image), ctx.GetConstId(ConstIdUint0))
			if sizeType == typeV3Int {
				size = b.EmitVectorShuffle(typeV2Int, size, size, 0, 1)
			}
			delta = b.EmitFDiv(typeV2Float, offset, b.EmitConvertSToF(typeV2Float, size))
		}

		return b.EmitFAdd(typeFloat, u, b.EmitCompositeExtract(typeFloat, delta, 0)),
			b.EmitFAdd(typeFloat, v, b.EmitCompositeExtract(typeFloat, delta, 1))
	}
	u2D, v2D := shiftUV(image2D, ctx.GetId(BlockContextIdTypeImage2d), typeV2Int)
	uArray, vArray := shiftUV(imageArray, ctx.GetId(BlockContextIdTypeImage2dArray), typeV3Int)
	coord2D := b.EmitCompositeConstruct(typeV2Float, u2D, v2D)
	coordArray := b.EmitCompositeConstruct(typeV3Float, uArray, vArray, layer)
	result := EmitResourceTypeSwitch(b, typeV4Float, is1D, is3D, isCubeOrArray,
		0, image2D, 0, imageArray, 0, coord2D, 0, coordArray,
		func(image, coordinate SpirvId, resourceType int) SpirvId {
			if resourceType == ResType1D || resourceType == ResType3D {
				return ctx.GetId(BlockContextIdTypeZeroVec4)
			}

			return gather(image, coordinate)
		})

	// Gather always returns four values, whatever the DMASK component.
	for i := range uint32(4) {
		value := b.EmitCompositeExtract(typeFloat, result, i)
		ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdata+i, b.EmitBitcast(typeUint, value))
	}
}

// imageTableIndices returns the image table index each dimension's array is
// read at: the bind's slot for the dimension the descriptor has, and the
// fallback slot 0 for the others, so stale slots are never loaded.
func imageTableIndices(b *SpvBuilder, ctx *SpirvBlockContext, binding uint32, is1D, is3D, isCubeOrArray SpirvId) [imageDimensionCount]SpirvId {
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	slot := b.EmitIAdd(typeUint, ctx.LoadPushConstantValue(b, PushConstantImageTableBase), b.EmitConstantUint(typeUint, binding))
	is2D := b.EmitLogicalNot(typeBool, b.EmitLogicalOr(typeBool, b.EmitLogicalOr(typeBool, is1D, is3D), isCubeOrArray))
	fallback := ctx.GetConstId(ConstIdUint0)

	var indices [imageDimensionCount]SpirvId
	for dimension, matches := range [imageDimensionCount]SpirvId{is1D, is2D, is3D, isCubeOrArray} {
		indices[dimension] = b.EmitSelect(typeUint, matches, slot, fallback)
	}

	return indices
}

// emitGetResinfo emits IMAGE_GET_RESINFO: the width, height and depth (or
// layer count) of the mip level in VADDR and the mip count, as integers in
// the dmask-selected VGPRs. Missing dimensions read as 1.
func emitGetResinfo(b *SpvBuilder, details *gcnSpec.MimgDetails, ctx *SpirvBlockContext, indices [imageDimensionCount]SpirvId, is1D, is3D, isCubeOrArray SpirvId) {
	typeInt := ctx.GetId(BlockContextIdTypeInt)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeV2Int := ctx.GetId(BlockContextIdTypeV2Int)
	typeV3Int := ctx.GetId(BlockContextIdTypeV3Int)
	typeV4Int := ctx.GetId(BlockContextIdTypeV4Int)
	images := [imageDimensionCount]SpirvId{}
	for dimension, ids := range [imageDimensionCount][4]SpirvId{
		imageDimension1D:      {BlockContextIdStaticTextures1d, BlockContextIdTypeSampledImage1d, BlockContextIdPtrUniformSampledImage1d, BlockContextIdTypeImage1d},
		imageDimension2D:      {BlockContextIdStaticTextures2d, BlockContextIdTypeSampledImage2d, BlockContextIdPtrUniformSampledImage2d, BlockContextIdTypeImage2d},
		imageDimension3D:      {BlockContextIdStaticTextures3d, BlockContextIdTypeSampledImage3d, BlockContextIdPtrUniformSampledImage3d, BlockContextIdTypeImage3d},
		imageDimension2DArray: {BlockContextIdStaticTextures2dArray, BlockContextIdTypeSampledImage2dArray, BlockContextIdPtrUniformSampledImage2dArray, BlockContextIdTypeImage2dArray},
	} {
		ptr := b.EmitAccessChain(ctx.GetId(ids[2]), ctx.GetId(ids[0]), indices[dimension])
		images[dimension] = b.EmitImage(ctx.GetId(ids[3]), b.EmitLoad(ctx.GetId(ids[1]), ptr))
	}

	// The mip level is the first VADDR register.
	lod := b.EmitBitcast(typeInt, ctx.LoadRegisterPointer(b, gcnSpec.OpVgpr0+details.Vaddr))
	one := b.EmitBitcast(typeInt, ctx.GetConstId(ConstIdUint1))
	info := EmitResourceTypeSwitch(b, typeV4Int, is1D, is3D, isCubeOrArray,
		images[imageDimension1D], images[imageDimension2D], images[imageDimension3D], images[imageDimension2DArray],
		lod, lod, lod, lod,
		func(image, lod SpirvId, resType int) SpirvId {
			levels := b.EmitImageQueryLevels(typeInt, image)
			switch resType {
			case ResType1D:
				width := b.EmitImageQuerySizeLod(typeInt, image, lod)

				return b.EmitCompositeConstruct(typeV4Int, width, one, one, levels)
			case ResType2D:
				size := b.EmitImageQuerySizeLod(typeV2Int, image, lod)

				return b.EmitCompositeConstruct(typeV4Int, b.EmitCompositeExtract(typeInt, size, 0), b.EmitCompositeExtract(typeInt, size, 1), one, levels)
			default:
				size := b.EmitImageQuerySizeLod(typeV3Int, image, lod)

				return b.EmitCompositeConstruct(typeV4Int, b.EmitCompositeExtract(typeInt, size, 0), b.EmitCompositeExtract(typeInt, size, 1), b.EmitCompositeExtract(typeInt, size, 2), levels)
			}
		},
	)

	// Write the dmask-selected components to consecutive VGPRs.
	vgprOffset := uint32(0)
	for i := range uint32(4) {
		if (details.Dmask>>i)&1 == 1 {
			val := b.EmitBitcast(typeUint, b.EmitCompositeExtract(typeInt, info, i))
			ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdata+vgprOffset, val)
			vgprOffset++
		}
	}
}

// storageRedBlueSwap exchanges a store's X and Z values when the push
// constant mask marks the binding's storage view as lacking its T#'s R/B swap.
func storageRedBlueSwap(b *SpvBuilder, ctx *SpirvBlockContext, binding uint32, x, z SpirvId) (SpirvId, SpirvId) {
	if binding >= 32 {
		return x, z
	}
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	swap := ctx.TestMask(b, ctx.LoadPushConstantValue(b, PushConstantStorageSwapMask), 1<<binding)

	return b.EmitSelect(typeFloat, swap, z, x), b.EmitSelect(typeFloat, swap, x, z)
}

// storeMipLod picks image_store_mip's mip operand (the VGPR after the coordinates).
func storeMipLod(resType int, coordY, coordZ, coordW SpirvId) SpirvId {
	switch resType {
	case ResType1D:
		return coordY
	case ResType2D:
		return coordZ
	}

	return coordW
}

// emitStoreMipWrite writes a texel when its mip is the view's base level; storage views bind only
// that level, so writes to other levels are dropped rather than landing in the wrong one.
func emitStoreMipWrite(b *SpvBuilder, ctx *SpirvBlockContext, imageId, coord, texel, lod SpirvId) {
	writeLabel := b.AllocId()
	mergeLabel := b.AllocId()
	isBaseLevel := b.EmitIEqual(ctx.GetId(BlockContextIdTypeBool), lod, b.EmitBitcast(ctx.GetId(BlockContextIdTypeInt), ctx.GetConstId(ConstIdUint0)))
	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(isBaseLevel, writeLabel, mergeLabel)
	b.EmitLabel(writeLabel)
	b.EmitImageWrite(imageId, coord, texel)
	b.EmitBranch(mergeLabel)
	b.EmitLabel(mergeLabel)
}

// cubeFaceCoord maps a cube sample's face coordinates from the [1, 2] range
// the CUBESC/CUBETC math produces (with its +1.5 bias) to the face layer's
// [0, 1]; other array coordinates pass through unchanged.
func cubeFaceCoord(b *SpvBuilder, ctx *SpirvBlockContext, coord, isCube SpirvId) SpirvId {
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeV3Float := ctx.GetId(BlockContextIdTypeV3Float)
	one := b.EmitConstantFloat(typeFloat, 1)
	shift := func(index uint32) SpirvId {
		value := b.EmitCompositeExtract(typeFloat, coord, index)
		return b.EmitSelect(typeFloat, isCube, b.EmitFSub(typeFloat, value, one), value)
	}

	return b.EmitCompositeConstruct(typeV3Float, shift(0), shift(1), b.EmitCompositeExtract(typeFloat, coord, 2))
}
