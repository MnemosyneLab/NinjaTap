use std::env;
use std::path::PathBuf;
use std::process::Command;

fn main() {
    println!("cargo:rerun-if-changed=native/capture_sf.c");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("android") {
        return;
    }

    let out_dir = PathBuf::from(env::var("OUT_DIR").expect("OUT_DIR not set"));
    let obj = out_dir.join("capture_sf.o");
    let lib = out_dir.join("libninjatap_capture_sf.a");

    let cc = env::var("CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER")
        .or_else(|_| env::var("CC_aarch64_linux_android"))
        .unwrap_or_else(|_| {
            "/opt/homebrew/share/android-ndk/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android36-clang"
                .into()
        });
    let ar = env::var("AR_aarch64_linux_android").unwrap_or_else(|_| {
        "/opt/homebrew/share/android-ndk/toolchains/llvm/prebuilt/darwin-x86_64/bin/llvm-ar".into()
    });

    let status = Command::new(&cc)
        .args([
            "-O3",
            "-Wall",
            "-Wextra",
            "-c",
            "native/capture_sf.c",
            "-o",
        ])
        .arg(&obj)
        .status()
        .unwrap_or_else(|e| panic!("failed to invoke {cc}: {e}"));
    assert!(status.success(), "compiling native/capture_sf.c failed");

    let status = Command::new(&ar)
        .args(["rcs"])
        .arg(&lib)
        .arg(&obj)
        .status()
        .unwrap_or_else(|e| panic!("failed to invoke {ar}: {e}"));
    assert!(status.success(), "archiving libninjatap_capture_sf.a failed");

    println!("cargo:rustc-link-search=native={}", out_dir.display());
    println!("cargo:rustc-link-lib=static=ninjatap_capture_sf");
    println!("cargo:rustc-link-lib=dylib=binder_ndk");
    println!("cargo:rustc-link-lib=dylib=android");
    println!("cargo:rustc-link-lib=dylib=z");
    println!("cargo:rustc-link-lib=dylib=dl");
}
