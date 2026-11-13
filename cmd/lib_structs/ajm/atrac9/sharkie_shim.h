#pragma once

// Decodes one frame into interleaved float samples on a 16-bit scale ([-32768, 32767] nominal, unclamped).
int SharkieAtrac9DecodeFloat(void* handle, const unsigned char* audio, float* pcm, int* bytesUsed);
