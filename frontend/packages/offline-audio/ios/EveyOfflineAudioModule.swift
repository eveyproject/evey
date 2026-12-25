import ExpoModulesCore
import UIKit

// The Apple half of the reduced download: the slices the server handed over
// are joined and repackaged as MP4 by the same embedded Go code as on
// Android. The audio pass and the player's own decoder stay Android's: this
// player decodes Dolby itself and takes the server's prepared copy otherwise.
public final class EveyOfflineAudioModule: Module {
  private static let progressInterval: TimeInterval = 0.5
  private let lock = NSLock()
  private var running = false

  public func definition() -> ModuleDefinition {
    Name("EveyOfflineAudio")

    Events("progress")

    AsyncFunction("joinSlices") { (dir: String, count: Int, outPath: String, durationMs: Double, _: String, promise: Promise) in
      guard self.claim() else {
        promise.reject("busy", "another offline job is already running")
        return
      }
      Thread.detachNewThread {
        defer { self.release() }
        // Some minutes of grace when the app leaves the screen mid-join; a
        // join cut short keeps its slices and is redone at the next start.
        var task = UIBackgroundTaskIdentifier.invalid
        task = UIApplication.shared.beginBackgroundTask(withName: "evey-offline-join") {
          UIApplication.shared.endBackgroundTask(task)
          task = .invalid
        }
        let done = NSLock()
        var finished = false
        let poller = Thread {
          while true {
            done.lock()
            let stop = finished
            done.unlock()
            if stop { break }
            self.sendEvent("progress", ["stage": "join", "permille": Int(EveyJoinPermille())])
            Thread.sleep(forTimeInterval: EveyOfflineAudioModule.progressInterval)
          }
        }
        poller.start()
        let failure = EveyJoinSlicesMP4(dir, Int32(count), outPath, Int64(durationMs))
        done.lock()
        finished = true
        done.unlock()
        if task != .invalid {
          UIApplication.shared.endBackgroundTask(task)
        }
        if let failure {
          let message = String(cString: failure)
          free(failure)
          let code = message.split(separator: ":", maxSplits: 1).first.map(String.init) ?? "failed"
          promise.reject(code.isEmpty ? "failed" : code, message)
          return
        }
        self.sendEvent("progress", ["stage": "join", "permille": 1000])
        promise.resolve(["slices": count, "path": outPath])
      }
    }

    Function("deleteSlices") { (dir: String, count: Int) in
      EveyDeleteSlices(dir, Int32(count))
    }

    Function("cancel") {
      EveyCancelJoin()
    }

    Function("isRunning") { () -> Bool in
      self.lock.lock()
      defer { self.lock.unlock() }
      return self.running
    }
  }

  private func claim() -> Bool {
    lock.lock()
    defer { lock.unlock() }
    if running { return false }
    running = true
    return true
  }

  private func release() {
    lock.lock()
    running = false
    lock.unlock()
  }
}
