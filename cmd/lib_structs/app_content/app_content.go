package app_content

import . "github.com/LamkasDev/sharkie/cmd/lib_structs"

const (
	NpUnifiedEntitlementLabelSize    = 17
	AppContentEntitlementLabelOffset = 20
	AppContentMountPointSize         = 16
	AppContentEntitlementKeySize     = 16
)

const (
	AppContentErrorNotInitialized   = 0x80D90001
	AppContentErrorParameter        = 0x80D90002
	AppContentErrorNotMounted       = 0x80D90004
	AppContentErrorNotFound         = 0x80D90005
	AppContentErrorMountFull        = 0x80D90006
	AppContentErrorDrmNoEntitlement = 0x80D90007
)

const AppContentMaxAddcontMounts = 64

type AppContentAddcontDownloadStatus uint32

const (
	AppContentAddcontDownloadStatusNoExtraData       = AppContentAddcontDownloadStatus(0)
	AppContentAddcontDownloadStatusNoInQueue         = AppContentAddcontDownloadStatus(1)
	AppContentAddcontDownloadStatusDownloading       = AppContentAddcontDownloadStatus(2)
	AppContentAddcontDownloadStatusDownloadSuspended = AppContentAddcontDownloadStatus(3)
	AppContentAddcontDownloadStatusInstalled         = AppContentAddcontDownloadStatus(4)
)

type AppContentAppParamId int32

const (
	AppContentAppParamIdSkuFlag           = AppContentAppParamId(0)
	AppContentAppParamIdUserDefinedParam1 = AppContentAppParamId(1)
	AppContentAppParamIdUserDefinedParam2 = AppContentAppParamId(2)
	AppContentAppParamIdUserDefinedParam3 = AppContentAppParamId(3)
	AppContentAppParamIdUserDefinedParam4 = AppContentAppParamId(4)
	AppContentAppParamSkuFlagFull         = 3
)

type AppContentInitParam struct {
	Reserved [32]byte
}

type AppContentBootParam struct {
	Reserved1 [4]byte
	Attr      uint32
	Reserved2 [32]byte
}

type AppContentAddcontInfo struct {
	EntitlementLabel NpUnifiedEntitlementLabel
	Status           AppContentAddcontDownloadStatus
}

type NpUnifiedEntitlementLabel struct {
	Data    [NpUnifiedEntitlementLabelSize]byte
	Padding [3]byte
}

func (label *NpUnifiedEntitlementLabel) String() string {
	return GoStringFixed(label.Data[:])
}

type AppContentMountPoint struct {
	Data [AppContentMountPointSize]byte
}

func (mountPoint *AppContentMountPoint) String() string {
	return GoStringFixed(mountPoint.Data[:])
}
