# scan

文档图像的经典计算机视觉：扫描仪扫出的页面与手机拍的文档照片，任何文字。三个操作：`process`（转正、透视矫正、纠偏、去阴影、去噪、增强、二值化）、`detectPage`（找出照片里的页面四边形，可以顺带裁切矫正）、`assessQuality`（模糊、反光、遮挡、不完整的打分与判定）。

- 契约：[`contract/openapi.yaml`](contract/openapi.yaml)；清单：[`gear.yaml`](gear.yaml)。改了契约后跑 `go generate ./gen/...`，再 `go mod tidy`。
- Go：`github.com/ZhijieGears/scan`；`scan.New(数据目录, 配置)` 实现生成的 `gen.Handler`，`Open`、`Handler`、`Manifest` 与 `New` 的签名每个 Gear 都一样（这个 Gear 没有数据，也收数据目录、不用它），launchpad 在进程内直接调，远程调用用 `gen.Client`。操作的错误响应引用契约里的 `#/components/responses/Problem`，`Gear.NewError` 用 `gearkit.ProblemFor` 填它：请求本身不能处理是 `gear.invalid_request`（不会变），时间预算用完是 `gear.timeout`（可以重试）；一张图、一页的问题写在它自己的结果里（`problems`）。
- 单独运行：`gear-scan serve --socket PATH` 或 `--port N`，配置用 `--config FILE`；`/healthz`、`/manifest` 与 `Gear-Timeout` 头来自 [gearkit](https://github.com/ZhijieGears/gearkit)。
- 没有加载单位：算法在调用之前什么都不建，`New` 只读配置（`limits`）。

功能目录分给这个 Gear 的功能：

- 扫描件处理：纠偏、透视矫正、去噪、增强、二值化、去阴影
- 拍照文档的边缘检测与裁切
- 文档图像质量判定：模糊、反光、遮挡、不完整

每个功能做到了哪一步、依据哪些标准与法规、五类候选找到了什么、比过哪些、选了哪个：[`candidates.yaml`](candidates.yaml)（写法见 devkit 的 README）。

## 像素从哪来

- 图片按 image Gear 的读法读：直接把 `github.com/ZhijieGears/image` 的 `ops` 当作库用（launchpad `gears/README.md` 2.2 节“只复用代码……当作普通的库依赖”），格式识别、解码前按文件头核对上限、炸弹与坏文件、EXIF 方向、多页 TIFF、RAW 的内嵌预览、输出的编码都是同一份代码，与 image 的行为一致，不另写一套。分工：image 管格式与通用变换，scan 管文档的视觉处理；要格式转换、缩放、ICC 转换的，先（或后）调 image。
- SVG 没有可扫描的像素，报 `unsupported`（不装 resvg）。HEIC 只在带 image 的构建标签 `heic` 时可用，与 image 相同。
- 处理在 8 位不透明的 RGBA 上做（带透明的先铺在白底上）；灰度取 ITU-R BT.601 的亮度。
- 结果图默认写成 PNG（二值化与文字在有损格式里会糊边），可以选 image 的全部输出格式。

## 上限、内存与时间

- 上限来自配置 `limits`（与 image 同名同义）：`file_bytes` 52428800、`pixels` 50000000（4800 万像素的手机照片放得下）、`side` 65535、`pages` 100；请求不能放宽。解码前按文件头核对，声明巨大尺寸的小文件不花解码的代价；输出（裁切给定的尺寸、纠偏扩大的画布）同样核对 `pixels`。
- 一页处理时活的对象约每像素 10 字节（两份 RGBA、一份灰度与解码的缓冲；能原地做的步骤——去阴影、增强、二值化——都原地做），默认上限下一页约 500 MB；Go 默认的 GOGC 100 下堆在回收前最多再大一倍，部署用 `GOMEMLIMIT` 限住整个进程。页一页一页地处理，处理完就放掉。`behavior_memory_test.go` 在 GOGC 5 下量 2400 万像素的一页走完全部步骤的峰值（9.6 字节每像素）。分析（纠偏、找页面、质量）都在缩小的图上做：纠偏在长边至多 1600 像素、找页面在 640（角点在 2048 上细化）、模糊在 2000、反光在 1000、遮挡在 600。
- 每页在一个 goroutine 上单线程处理（对比时 OpenCV 也设成一个线程）。每一步在循环里每 64 行看一次请求的期限，期限到了整个请求以 `gear.timeout` 结束；这个 Gear 不跑 WebAssembly，没有停不下来的调用。

## 算法

各部分的依据、参数与候选见 `candidates.yaml` 的 `note` 与 `refs`，这里只写约定与取舍。

- **坐标与角度**：像素坐标，x 向右、y 向下，原点在左上像素的左上角（像素中心在 +0.5）；四边形的角按页面上的样子排：左上、右上、右下、左下；角度以度计，屏幕上逆时针为正。缩小 f 倍的分析图上的点 x 在原图是 x·f。
- **纠偏**：投影轮廓（Postl 1986，Leptonica 的差分平方和），先 1° 一步扫 ±max_angle，再在最好的角度两侧 1° 内 0.05° 一步；横排与竖排各扫一遍，峰高的定行的方向。点按到两个最近的格分摊、轮廓再在 3 格上平滑，否则像素网格让 0° 与 45° 附近出现假的尖峰。行长有限时顶上是一段平台（n 像素长的行到 atan(2/n) 才动），取 1% 以内的平台的中点。置信度 1 − 平均/峰值；没有墨的页是 0。上下颠倒（180°）不读文字分不出来，留给 `rotate`。1° 的粗扫只用四分之一的墨点（按阅读顺序每隔三个取一个），0.05° 的细扫用全部。
- **方向不在这里**：整页转了 90° 或 180° 要读懂文字才分得出（0° 与 180° 的行一样直），经典方法只认拉丁字母（Leptonica `pixOrientDetect` 数升部与降部），覆盖各种文字的都是学到的分类器（Tesseract OSD、PP-LCNet_x1_0_doc_ori、docTR），核心是推理运行时与文字模型，与 OCR 的 Gear 共用（launchpad `gears/README.md` 1.1 节“按共用核心划 Gear”）。scan 报出行是横是竖（`deskew.lines`，即 90° 的奇偶），并收 `rotate`，由调用方按 OCR 给的方向转。
- **找页面**：缩小到 640 的彩色图，σ 1.5 的高斯，每个像素取梯度最大的通道（颜色不同而亮度相近的桌面也看得到），Canny（高低阈 5 与 2.5 级每像素），按梯度方向 ±3° 投 Hough 票，取 40 条峰值线；横向两条、纵向两条组成四边形，图的边框也作为候选（被画框切掉的那条边），要求凸、面积至少 5%、至少三条真实的边、每条真实的边支持至少 0.25，边框代替的边旁边的真实的边在靠近边框的五分之一上支持至少 0.5（页面真的伸到了画外）；置信度是可见周长上有同向边缘的比例（边框代替的边算可见、无支持），按 置信度 × 面积比^0.3 选最好的。角点在长边至多 2048 的图上沿每条边 63 个点找跨边的最大亮度阶跃，最小二乘拟合、去掉最远的五分之一再拟合。找不到就报原因，不给猜测。
- **透视矫正**：四个角的单应（DLT），双线性采样（沿一行分子与分母按常数步长增加，8 位定点的权重，与 OpenCV 的 remap 同样）；宽高比按 Zhang 与 He（2007）从透视恢复（针孔相机、主点在图中心），近似平行四边形时用对边的平均长度；高取左右两边较长的一条。
- **二值化**：Otsu（1979）、Sauvola（2000，R = 128）、Wolf 与 Jolion（2004）；窗口的均值与方差用逐列的滑动和，内存只要一行，不建整页的积分图；阈值比较两边的平方，不开平方根；窗口在页边只含页内的像素。默认 Sauvola、k 0.2、窗口取短边的 2%（至少 15）。
- **去阴影**：Leptonica pixBackgroundNorm 的做法：缩小至多 8 倍后每个通道做闭运算（先最大再最小，van Herk 与 Gil-Werman 的分块算法，窗口内的墨被去掉）、再同样大小的盒式平滑，原图乘以 255 / 背景（增益在小图上算，双线性插回，像素不做除法）；窗口默认短边的 4%（至少 15）。
- **去噪**：中值滤波，边缘像素外延（与 OpenCV medianBlur 一致，用例逐像素对照）。3×3（默认）取每列排好的三个值、再取 max(各列最小)、各列中位数的中位数、min(各列最大) 三者的中位数（Paeth 1990），一次处理 8 个字节（按字节的无符号比较，Hacker's Delight 2-18）；更大的窗口用 Huang（1979）的滑动直方图。
- **增强**：`stretch`（默认）把亮度的 1% 与 99% 分位拉到黑白；`clahe`（Zuiderveld 1994）按 OpenCV 的剪裁方式；都只改亮度、保留色度。
- **质量**：页面在图外的部分按纸色填，不算反光与遮挡。模糊照 scikit-image 0.26 的 `measure.blur_effect`（Crété-Roffet 2007），用例与它对照到 0.002 以内；默认阈值 0.35：用例页（11 像素的字）上 σ 0.7 的高斯通过、σ 1.5 不通过，相当于 2000 像素长边的 A4 页上约 σ 3.5 的模糊。反光是接近饱和（亮度至少 245 且比纸亮 12 级以上）、近白的连片；遮挡是与纸色差 60 级以上、开运算（短边 4% 的方块）后还在、碰到页边的区域；不完整是页面周长落在图外的比例，或没有页面时内容碰到图边的最长比例（先去阴影，整条是暗的边当作扫描仪的盖子跳过）。

## 用例与参照

- `tests/cases/<操作>.json`，一个操作一个文件；每个用例是一批里的一项（`value` 是图片），`params` 是整批的参数，其余字段是期望的结果。
- **用例由 `tests/make` 生成**（`go run ./tests/make tests`，`TestGeneratedCasesAreCurrent` 逐字节核对）：页面从字形轮廓矢量渲染（Go Regular 与 Noto Sans Arabic、Devanagari、CJK 的子集，`tests/make/fonts/`，SIL OFL 1.1），按已知的角度转、按已知的针孔相机拍（倾斜、偏航、滚转、焦距，单应由相机算出，四个角就是真值）、加已知 σ 的高斯模糊、已知的光照、高光与手指、椒盐噪声。期望值是这些真值：角度、角点、画布大小、墨的掩码（覆盖至少一半的像素）、矫正后的平面页面、周长落在图外的比例（每条边 4000 个点数出来）。生成器不调被测的实现。
- **比较**在 `scancheck`（测试与 bench 共用）：`{near, within}` 是绝对容差、`{min, max}` 是范围、`{check: image}` 核对格式与尺寸并按 `metric` 与参照图比：`exact`（逐像素）、`psnr`（亮度，dB）、`fmeasure`（墨的 F 值，DIBCO 的算法）；尺寸不同时按最近像素对齐。
- **参照的输出**在 `tests/sources/`（`bench/native/scan_parts.py export ../tests/sources` 从用例的输入写出，运行方式写在脚本开头）：`opencv.json`（OpenCV 5.1.0：Otsu、medianBlur、CLAHE）、`doxa.json`（doxapy 0.9.9：Otsu、Sauvola、Wolf）、`scikit-image.json`（0.26.0：Otsu、Sauvola、`blur_effect`）。生成器用它们定期望：二值化的 F 值不低于最差的参照减 0.01，中值滤波与 OpenCV 逐像素相同，CLAHE 与 OpenCV 的 PSNR 至少 30 dB，模糊分与 scikit-image 差 0.002 以内。去阴影没有参照库，期望是去掉光照后的真值页（PSNR 至少 24 dB），去阴影后二值化不低于知道光照的理想阈值减 0.05。`reference_test.go` 核对每份参照的输出也满足用例自己的比较。
- 用例页面小（420×560 的扫描、480×640 的照片），`tests/cases` 约 5 MB；大图（A4 300 dpi、1200 万与 4800 万像素的照片）在 bench 里生成。
- **公开数据**：`tests/sources/smartdoc15/` 是 ICDAR 2015 SmartDoc 挑战 1 的样例集（[Zenodo 1230218](https://zenodo.org/records/1230218)，Chazalon 等，CC BY 4.0）里三段视频各取首、中、末三帧，缩成一半，页面角点取它的真值（`extract.py` 写明怎样取）；`detectPage` 的这 9 个用例的 `source` 是那个网址，角点容差 4 像素。完整的测试集 1.5 GB，不下载。

## 跟随的上游

| 部分 | 上游 | 多久对照 |
| --- | --- | --- |
| 解码与编码 | [ZhijieGears/image](https://github.com/ZhijieGears/image) 的 `ops` | image 每发一个版本 |
| 二值化、中值、CLAHE 的参照 | [OpenCV](https://github.com/opencv/opencv)、[doxa](https://github.com/brandonmpetty/Doxa) | 每季度一次，或改用例时 |
| 模糊分 | [scikit-image](https://github.com/scikit-image/scikit-image) `measure.blur_effect` | 每季度一次 |
| 纠偏与背景归一 | [Leptonica](https://github.com/DanBloomberg/leptonica) `skew.c`、`adaptmap.c` | 每半年一次 |

## 候选与选择

**结论：十一个部分都选自己写的 Go**（各项读数、候选与理由在 `candidates.yaml`；读数是 `bench/results/2026-12-19-2a7c8da` 的两轮中位数，性能电源模式，别的程序约占 0.1 核）。

| 部分 | 自己写 | 进程内最快的别的形态 | 原生最快（参照） |
| --- | --- | --- | --- |
| 纠偏 | 13.0 ms | Leptonica@wasm 21.8 ms | Leptonica 11.2 ms |
| 透视矫正 | 23.1 ms | OpenCV@wasm 46.4 ms | OpenCV 5.0 ms |
| 去噪 | 51.5 ms | OpenCV@wasm 25.2 ms（常驻多约 100 MB，模块 7.8 MB） | OpenCV 1.7 ms |
| 增强 | 21.5 ms | OpenCV@wasm 33.1 ms | OpenCV 12.2 ms |
| 二值化 | 13.4 ms | doxa@wasm 31.5 ms | doxa 6.5 ms |
| 去阴影 | 56.0 ms | Leptonica@wasm 100.8 ms | Leptonica 30.3 ms |
| 模糊判定 | 10.3 ms | —（scikit-image 18.6 ms，Python） | — |

- 每个值是一个用例的耗时，用例里有一张约 850 万到 1200 万像素的大图（`bench/inputs`），所以读数大致是“一页 A4 300 dpi 或一张 1200 万像素照片”的量级。
- **为什么不要原生的 C/C++**：Go 的 Gear 在 launchpad 的主程序里跑，原生的 C/C++ 只能经 cgo（每个 launchpad 的构建都要带 C 工具链、按平台交叉编译）或单独的进程；一页省几十毫秒，比 OCR 与文档流程里别的步骤小得多，不值得。原生读数留作参照：将来某个项目改成 C 构建时能省多少。
- **为什么去噪也不用 OpenCV@wasm**：它一页约省 26 ms，但要带 7.8 MB 的模块，每个实例常驻多约 100 MB（自己写的约 0.06 MB）。
- **什么时候再看**：某个项目大量去噪（每秒几十页以上）或整条流水线要压到每页几十毫秒时，比 OpenCV@wasm 与 cgo；Go 有了 SIMD 内建函数时重写 3×3 中值与二值化；Leptonica、doxa、OpenCV 发了新版本时，用 `bench/adapt/*/wasm/build.sh` 重编再比。
- 页面边缘检测、反光判定、遮挡判定、不完整判定只有自己写的过得了用例，适配已定，不测（页面边缘检测的候选 OpenCV 常用写法 10/17、aktujo-scan 与 scanic 6/17，DocAligner 的权重没有许可）。
- 加载：这个 Gear 没有加载单位，全部加载约 0.1 ms（`candidates.yaml` 的 `load`）。

用 devkit 的 `gearbench` 量（用法与 `bench/` 的约定见 devkit 的 README），原始输出在 `bench/results/`；报“可以测了”之前跑 `gearbench -check <部分名>…`。`bench/` 的分工：

- `bench/cases`：每个部分的用例，从 `tests/cases/` 选，另加在 bench 里生成的大图（`bench/inputs`）。
- `bench/adapt/<候选>`：每个候选的 `Prepare`（解码、建选项，在计时之外）与 `Run`（计时）。
- `bench/compare/parts.go`：每个部分的候选与 `Check`（像素与角度比不了逐字节，按用例的容差判）。
- `bench/footprint/<程序>`：一行 `measure.Run`，量常驻内存；没通过适配的候选没有程序、不计时，只跑正确性测试。
- 交付形态（gears.md 2.3 节第二步）：领先的原生候选编成 wasm32-wasip1，经 gearkit 的 wasmpool 在进程内跑，候选名 `<名字>@wasm`：`bench/adapt/leptonica`、`bench/adapt/doxa`、`bench/adapt/opencv`，各带 `.wasm` 与 `wasm/build.sh`（钉住源码与 wasi-sdk 34 的 sha256；OpenCV 的还要 cmake 4.2.1，经 `uv tool run`）。它们只在 `bench/` 这个单独的模块里，Gear 的程序不带它们。
- 别的语言按原生方式量的候选列在 `bench/native.yaml`：`bench/native/scan_parts.py`（OpenCV、scikit-image、doxa、deskew 的 Python 包）；Leptonica 1.87.0 由 `bench/native/leptonica/build.sh` 按钉住的 sha256 下载、静态编译，连同 C 计时程序 `scan_lept.c`，放在 `~/.cache/scan-bench-leptonica`，所以跑 bench 要 C 编译器；Rust 的候选（imageproc、aktujo-scan、leptonica-rs）在 `bench/native/rust`（`Cargo.lock` 钉住，`cargo build --locked`），同一个程序也编得成 wasm32-wasip1；scanic 在 `bench/native/scanic`（Node.js，`package-lock.json` 钉住，`npm ci`；Node 里没有 canvas，用 @napi-rs/canvas 代替）。

## 版本

Go 1.27.5。

## 许可证

Apache-2.0。`tests/make/fonts/` 的字体子集是 SIL Open Font License 1.1（`tests/make/fonts/OFL.txt`）。
