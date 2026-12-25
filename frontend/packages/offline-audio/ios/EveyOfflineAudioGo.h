// The entry points of go/ioslib, as that package exports them. A returned
// string is an error message the caller frees; NULL is success.
#ifndef EVEY_OFFLINE_AUDIO_GO_H
#define EVEY_OFFLINE_AUDIO_GO_H

char *EveyJoinSlicesMP4(const char *dir, int count, const char *outPath, long long durationMs);
long long EveyJoinPermille(void);
void EveyCancelJoin(void);
void EveyDeleteSlices(const char *dir, int count);

#endif
