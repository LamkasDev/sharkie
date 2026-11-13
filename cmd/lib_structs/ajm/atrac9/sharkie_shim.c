// Sharkie addition (not part of LibAtrac9): exposes decoded PCM before 16-bit quantization.
#include "decoder.h"
#include "structures.h"

#include "sharkie_shim.h"

int SharkieAtrac9DecodeFloat(void* handle, const unsigned char* audio, float* pcm, int* bytesUsed)
{
	Atrac9Handle* h = (Atrac9Handle*)handle;
	short scratch[MAX_FRAME_SAMPLES * MAX_CHANNEL_COUNT];
	int status = Decode(h, audio, (unsigned char*)scratch, bytesUsed);
	if (status != ERR_SUCCESS)
	{
		return status;
	}

	const int channelCount = h->Frame.Config->ChannelCount;
	const int sampleCount = h->Frame.Config->FrameSamples;
	int i = 0;
	for (int smpl = 0; smpl < sampleCount; smpl++)
	{
		for (int ch = 0; ch < channelCount; ch++, i++)
		{
			pcm[i] = (float)h->Frame.Channels[ch]->Pcm[smpl];
		}
	}

	return ERR_SUCCESS;
}
