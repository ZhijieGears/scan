// scan-parts MODE DIR runs a Rust candidate on DIR/<n>.pnm (and DIR/<n>.args, numbers separated by spaces) for the
// bench (bench/native/scan_parts.py, devkit v0.17.0 gearbench): once, writing DIR/<n>.out.ppm or printing
// "result <n> ..." lines, then GEARBENCH_COUNT times, printing "value <ns> <cpu-ns> <B>" per run and per file, the bytes
// counted by the global allocator below, and with GEARBENCH_MEM=1 "mem <bytes>", the bytes still allocated after a
// run above before it.
use std::alloc::{GlobalAlloc, Layout, System};
use std::sync::atomic::{AtomicI64, Ordering};
use std::time::Instant;

use image::{GrayImage, Rgb, RgbImage};
use imageproc::geometric_transformations::{Border, Interpolation, Projection, warp_into};

struct Counting;

static ALLOCATED: AtomicI64 = AtomicI64::new(0);
static LIVE: AtomicI64 = AtomicI64::new(0);

unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, l: Layout) -> *mut u8 {
        ALLOCATED.fetch_add(l.size() as i64, Ordering::Relaxed);
        LIVE.fetch_add(l.size() as i64, Ordering::Relaxed);
        // SAFETY: the layout is the caller's, passed on unchanged.
        unsafe { System.alloc(l) }
    }
    unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
        LIVE.fetch_sub(l.size() as i64, Ordering::Relaxed);
        // SAFETY: p was allocated by System.alloc with this layout.
        unsafe { System.dealloc(p, l) }
    }
}

#[global_allocator]
static GLOBAL: Counting = Counting;

enum Input {
    Rgb(RgbImage, Vec<f32>),
    Gray(GrayImage),
    Pix(leptonica::Pix),
}

fn cpu_ns() -> i64 {
    let mut t = std::mem::MaybeUninit::<[i64; 2]>::uninit();
    // SAFETY: clock_gettime writes a struct timespec (two 64-bit fields on 64-bit Linux) into t.
    unsafe {
        unsafe extern "C" {
            fn clock_gettime(clock: i32, tp: *mut [i64; 2]) -> i32;
        }
        clock_gettime(2, t.as_mut_ptr());
        let t = t.assume_init();
        t[0] * 1_000_000_000 + t[1]
    }
}

fn run(mode: &str, input: &Input, n: usize, dir: &str, write: bool) {
    match (mode, input) {
        ("warp-imageproc", Input::Rgb(m, a)) => {
            let from = [(a[0], a[1]), (a[2], a[3]), (a[4], a[5]), (a[6], a[7])];
            let (w, h) = (a[8] as u32, a[9] as u32);
            let to = [(0.0, 0.0), (w as f32, 0.0), (w as f32, h as f32), (0.0, h as f32)];
            let p = Projection::from_control_points(from, to).expect("a projection through the corners");
            let mut out = RgbImage::new(w, h);
            warp_into(m, p, Interpolation::Bilinear, Border::Constant(Rgb([255, 255, 255])), &mut out);
            if write {
                write_ppm(&format!("{dir}/{n}.out.ppm"), &out);
            }
        }
        ("median-imageproc", Input::Rgb(m, _)) => {
            let out = imageproc::filter::median_filter(m, 1, 1);
            if write {
                write_ppm(&format!("{dir}/{n}.out.ppm"), &out);
            }
        }
        ("page-aktujo", Input::Rgb(m, _)) => {
            let q = aktujo_scan::find_corners(m);
            if write {
                let (w, h) = (m.width() as f32, m.height() as f32);
                match q {
                    Some(q) => {
                        let p: Vec<String> = q.points.iter().map(|c| format!("{} {}", c[0] * w, c[1] * h)).collect();
                        println!("result {n} found {}", p.join(" "));
                    }
                    None => println!("result {n} none"),
                }
            }
        }
        ("skew-aktujo", Input::Gray(g)) => {
            let a = aktujo_scan::skew(g);
            if write {
                println!("result {n} {a}");
            }
        }
        ("skew-leptonica-rs", Input::Pix(p)) => {
            // As the C bench program does (bench/native/leptonica/scan_lept.c): 1 bit at 160, ±45°, reductions 2 and 1.
            let b = leptonica::color::threshold_to_binary(p, 160).expect("binary");
            let o = leptonica::recog::skew::SkewDetectOptions {
                sweep_range: 45.0, sweep_delta: 1.0, min_bs_delta: 0.01, sweep_reduction: 2, bs_reduction: 1,
            };
            let r = leptonica::recog::skew::find_skew(&b, &o);
            if write {
                match r {
                    Ok(r) => println!("result {n} ok {} {}", r.angle, r.confidence),
                    Err(e) => println!("result {n} none {e}"),
                }
            }
        }
        ("shadow-leptonica-rs", Input::Pix(p)) => {
            let o = leptonica::filter::adaptmap::BackgroundNormOptions { bg_val: 255, ..Default::default() };
            let out = leptonica::filter::adaptmap::background_norm(p, &o).expect("background_norm");
            if write {
                let (w, h) = (out.width(), out.height());
                let mut m = RgbImage::new(w, h);
                for y in 0..h {
                    for x in 0..w {
                        let (r, g, b) = leptonica::core::pixel::extract_rgb(out.get_pixel(x, y).unwrap_or(0));
                        m.put_pixel(x, y, Rgb([r, g, b]));
                    }
                }
                write_ppm(&format!("{dir}/{n}.out.ppm"), &m);
            }
        }
        _ => panic!("no mode {mode} for this input"),
    }
}

// write_ppm writes a binary PPM (P6, https://netpbm.sourceforge.net/doc/ppm.html), which every reader takes.
fn write_ppm(path: &str, m: &RgbImage) {
    let mut b = format!("P6\n{} {}\n255\n", m.width(), m.height()).into_bytes();
    b.extend_from_slice(m.as_raw());
    std::fs::write(path, b).expect("write");
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let (mode, dir) = (args[1].as_str(), args[2].as_str());
    let mut inputs = Vec::new();
    for n in 0.. {
        let path = format!("{dir}/{n}.pnm");
        if !std::path::Path::new(&path).exists() {
            break;
        }
        if mode.ends_with("-leptonica-rs") {
            inputs.push(Input::Pix(leptonica::io::read_image(&path).expect("read")));
            continue;
        }
        let img = image::open(&path).expect("read");
        let a: Vec<f32> = std::fs::read_to_string(format!("{dir}/{n}.args"))
            .unwrap_or_default()
            .split_whitespace()
            .map(|v| v.parse().expect("number"))
            .collect();
        inputs.push(if mode == "skew-aktujo" { Input::Gray(img.to_luma8()) } else { Input::Rgb(img.to_rgb8(), a) });
    }
    for (n, i) in inputs.iter().enumerate() {
        run(mode, i, n, dir, true);
    }
    if std::env::var("GEARBENCH_MEM").as_deref() == Ok("1") {
        let before = LIVE.load(Ordering::Relaxed);
        for (n, i) in inputs.iter().enumerate() {
            run(mode, i, n, dir, false);
        }
        println!("mem {}", LIVE.load(Ordering::Relaxed) - before);
    }
    let count: usize = std::env::var("GEARBENCH_COUNT").ok().and_then(|v| v.parse().ok()).unwrap_or(5);
    for _ in 0..count {
        let a0 = ALLOCATED.load(Ordering::Relaxed);
        let (w0, c0) = (Instant::now(), cpu_ns());
        for (n, i) in inputs.iter().enumerate() {
            run(mode, i, n, dir, false);
        }
        let (wall, cpu) = (w0.elapsed().as_nanos() as i64, cpu_ns() - c0);
        let k = inputs.len() as i64;
        println!("value {} {} {}", wall / k, cpu / k, (ALLOCATED.load(Ordering::Relaxed) - a0) / k);
    }
}
