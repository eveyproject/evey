require 'json'

package = JSON.parse(File.read(File.join(__dir__, '..', 'package.json')))

# The Go half (mkvgo's join and MP4 repackaging) is built from ../go, never
# checked in: refresh-ios.sh writes it when it is missing.
go_framework = File.join(__dir__, 'build', 'EveyOfflineAudioGo.xcframework')
unless File.exist?(go_framework)
  system('sh', File.join(__dir__, '..', 'go', 'refresh-ios.sh')) || raise('EveyOfflineAudio: go/refresh-ios.sh failed')
end

Pod::Spec.new do |s|
  s.name           = 'EveyOfflineAudio'
  s.version        = package['version']
  s.summary        = package['description']
  s.description    = package['description']
  s.license        = 'UNLICENSED'
  s.author         = 'Evey'
  s.homepage       = 'https://github.com/eveyproject/evey'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { git: 'https://github.com/eveyproject/evey.git' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'

  s.source_files = '*.{h,m,swift}'
  s.public_header_files = '*.h'
  s.vendored_frameworks = 'build/EveyOfflineAudioGo.xcframework'
  # What the Go runtime links against.
  s.frameworks = 'CoreFoundation', 'Security'
  s.libraries = 'resolv'
  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
