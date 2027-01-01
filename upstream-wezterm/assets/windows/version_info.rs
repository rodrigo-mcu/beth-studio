// Beth Studio (patch 0225): the version that Windows shows in the properties of
// a program. The build.rs of `wezterm`, `wezterm-mux-server` and
// `bethstudio-setup` include this file; `release.ps1` sets BETHSTUDIO_VERSION.
// Without it (a development build) the version is 0.0.0-dev.

/// The VERSIONINFO block of a resource script that already includes winres.h.
fn version_info(file_name: &str, description: &str) -> String {
    println!("cargo:rerun-if-env-changed=BETHSTUDIO_VERSION");
    let version = std::env::var("BETHSTUDIO_VERSION")
        .ok()
        .filter(|v| !v.is_empty())
        .unwrap_or_else(|| "0.0.0-dev".to_string());
    assert!(
        version
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '.' || c == '-'),
        "BETHSTUDIO_VERSION is not a version: {}",
        version
    );
    // 0.9.0-rc.1 -> 0,9,0,0
    let mut numbers: Vec<u16> = version
        .split('-')
        .next()
        .unwrap()
        .split('.')
        .map(|n| n.parse().expect("BETHSTUDIO_VERSION: number"))
        .collect();
    numbers.resize(4, 0);
    let numbers = numbers
        .iter()
        .map(|n| n.to_string())
        .collect::<Vec<_>>()
        .join(",");
    let internal_name = file_name.trim_end_matches(".exe");
    format!(
        r#"
1 VERSIONINFO
FILEVERSION     {numbers}
PRODUCTVERSION  {numbers}
FILEFLAGSMASK   VS_FFI_FILEFLAGSMASK
FILEFLAGS       0
FILEOS          VOS__WINDOWS32
FILETYPE        VFT_APP
FILESUBTYPE     VFT2_UNKNOWN
BEGIN
    BLOCK "StringFileInfo"
    BEGIN
        BLOCK "040904E4"
        BEGIN
            VALUE "CompanyName",      "Beth Studio\0"
            VALUE "FileDescription",  "{description}\0"
            VALUE "FileVersion",      "{version}\0"
            VALUE "LegalCopyright",   "(c) Rodrigo Peres Assis. Based on WezTerm, (c) Wez Furlong (MIT)\0"
            VALUE "InternalName",     "{internal_name}\0"
            VALUE "OriginalFilename", "{file_name}\0"
            VALUE "ProductName",      "Beth Studio\0"
            VALUE "ProductVersion",   "{version}\0"
        END
    END
    BLOCK "VarFileInfo"
    BEGIN
        VALUE "Translation", 0x409, 1252
    END
END
"#
    )
}
