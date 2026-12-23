//go:build ios

// The C entry points of the reduced-download reassembly for the Apple build
// (refresh-ios.sh links this into the EveyOfflineAudio pod). Strings returned
// are owned by the caller, who frees them; a nil error means success.
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	offlineaudio "github.com/gravity-zero/evey-offline-audio"
)

//export EveyJoinSlicesMP4
func EveyJoinSlicesMP4(dir *C.char, count C.int, outPath *C.char, durationMs C.longlong) *C.char {
	if err := offlineaudio.JoinSlicesMP4(C.GoString(dir), int(count), C.GoString(outPath), int64(durationMs)); err != nil {
		return C.CString(err.Error())
	}
	return nil
}

//export EveyJoinPermille
func EveyJoinPermille() C.longlong { return C.longlong(offlineaudio.JoinPermille()) }

//export EveyCancelJoin
func EveyCancelJoin() { offlineaudio.CancelJoinMP4() }

//export EveyDeleteSlices
func EveyDeleteSlices(dir *C.char, count C.int) {
	offlineaudio.DeleteSlices(C.GoString(dir), int(count))
}

func main() {}
