import AVFoundation
import ExpoModulesCore

/**
 * The Apple half of the capability probe. It answers what the display renders
 * and what the device is; the audio half stays Android's, where the output
 * chain has to be asked. AVPlayer decodes and downmixes on its own here.
 *
 * Functions absent from this module are absent on purpose: the JS side reads
 * a missing function as "no answer" and keeps the server's defaults.
 */
public final class EveyMediaCapsModule: Module {
  public func definition() -> ModuleDefinition {
    Name("EveyMediaCaps")

    // HDR formats the screen renders now, as evey names. Empty means SDR and
    // the server keeps its tone-mapping. Read per call: an external display
    // or Low Power Mode changes the answer under a running app.
    AsyncFunction("getHdrTypes") { () -> [String] in
      guard AVPlayer.eligibleForHDRPlayback else {
        return []
      }
      let modes = AVPlayer.availableHDRModes
      var types: [String] = []
      if modes.contains(.hdr10) {
        types.append("hdr10")
      }
      if modes.contains(.hlg) {
        types.append("hlg")
      }
      if modes.contains(.dolbyVision) {
        types.append("dovi")
      }
      return types
    }

    // No shared Downloads collection an app may write to without a picker.
    Function("getPublicDownloadsDir") { () -> String? in
      return nil
    }

    Function("deleteFile") { (path: String) -> Bool in
      let manager = FileManager.default
      try? manager.removeItem(atPath: path)
      return !manager.fileExists(atPath: path)
    }

    // Same-volume rename; false instead of a throw, like the Android half.
    Function("moveFile") { (from: String, to: String) -> Bool in
      do {
        try FileManager.default.moveItem(atPath: from, toPath: to)
        return true
      } catch {
        return false
      }
    }

    Function("getDeviceProfile") { () -> [String: Any] in
      let totalMb = Int(ProcessInfo.processInfo.physicalMemory / (1024 * 1024))
      return [
        "lowRam": false,
        "totalMb": totalMb,
        "memoryClassMb": 0,
        "liteMode": "auto"
      ]
    }
  }
}
