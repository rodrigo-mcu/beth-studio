Pod::Spec.new do |s|
  s.name           = 'BethSsh'
  s.version        = '0.0.1'
  s.summary        = 'Terminal SSH do Beth Studio: núcleo Go, SwiftTerm e cofre do iPhone.'
  s.license        = { :type => 'Proprietary' }
  s.author         = 'MCU'
  s.homepage       = 'https://bethstudio.dev'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { :path => '.' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'
  s.dependency 'SwiftTerm'

  s.source_files = '*.swift'
  # Gerado por scripts/build-core.sh; não entra no Git.
  s.vendored_frameworks = 'Frameworks/BethSSHCore.xcframework'
  s.frameworks = 'Security', 'LocalAuthentication'
  s.libraries = 'resolv' # o DNS do Go usa res_search

  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
