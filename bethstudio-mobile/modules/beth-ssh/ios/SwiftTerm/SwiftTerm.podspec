# O SwiftTerm não tem podspec. As fontes vêm do commit travado em
# scripts/build-core.sh, sem mudança, mais os dois arquivos que o plugin de
# build dele gera. Assim o app não depende do Swift Package (que traz três
# pacotes que o iPhone não usa e pede -skipPackagePluginValidation no xcodebuild).
Pod::Spec.new do |s|
  s.name           = 'SwiftTerm'
  s.version        = '1.99.8'
  s.summary        = 'Emulador de terminal de Miguel de Icaza.'
  s.license        = { :type => 'MIT', :file => 'LICENSE' }
  s.author         = 'Miguel de Icaza'
  s.homepage       = 'https://github.com/migueldeicaza/SwiftTerm'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '6.0'
  s.source         = { :path => '.' }
  s.static_framework = true
  s.source_files   = 'Sources/**/*.swift'
  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
