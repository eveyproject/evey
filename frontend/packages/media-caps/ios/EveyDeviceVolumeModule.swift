#if os(iOS)
import AVFoundation
import ExpoModulesCore
import MediaPlayer
import UIKit

// The device media volume, for the player's own volume bar. The system gives
// no setter: the level is written through the slider of a volume view kept
// off screen, which also keeps the system volume overlay from showing.
public final class EveyDeviceVolumeModule: Module {
  private static let steps = 16
  private var volumeView: MPVolumeView?

  public func definition() -> ModuleDefinition {
    Name("EveyDeviceVolume")

    AsyncFunction("getDeviceVolumeSteps") { () -> Int in
      EveyDeviceVolumeModule.steps
    }

    AsyncFunction("getDeviceVolume") { () -> Double in
      Double(AVAudioSession.sharedInstance().outputVolume)
    }

    AsyncFunction("setDeviceVolume") { (fraction: Double) -> Double in
      guard let slider = self.slider() else {
        throw Exception(name: "device_volume_unavailable", description: "no volume slider")
      }
      slider.setValue(Float(min(max(fraction, 0), 1)), animated: false)
      slider.sendActions(for: .valueChanged)
      return Double(slider.value)
    }.runOnQueue(.main)

    OnDestroy {
      DispatchQueue.main.async { [volumeView = self.volumeView] in
        volumeView?.removeFromSuperview()
      }
    }
  }

  private func slider() -> UISlider? {
    if volumeView == nil {
      let window = UIApplication.shared.connectedScenes
        .compactMap { $0 as? UIWindowScene }
        .flatMap { $0.windows }
        .first { $0.isKeyWindow }
      guard let window else { return nil }
      let view = MPVolumeView(frame: CGRect(x: -2000, y: -2000, width: 1, height: 1))
      view.alpha = 0.01
      view.isUserInteractionEnabled = false
      window.addSubview(view)
      volumeView = view
    }
    return volumeView?.subviews.compactMap { $0 as? UISlider }.first
  }
}
#endif
