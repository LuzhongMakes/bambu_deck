# 第三方组件和项目边界

Bambu Deck 是独立的个人学习项目，与拓竹科技、Bambu Lab、OrcaSlicer 及下列项目没有官方隶属、赞助或背书关系。名称与机型仅用于说明兼容性。项目 LICENSE 只约束可独立授权的原创内容，不对下列组件附加非商业条件。

## 外部软件

- [Bambu Studio](https://github.com/bambulab/BambuStudio#license) 声明采用 AGPL-3.0，网络插件另含非自由库。切片通过用户另行安装的 CLI 运行。基础版不附送 Studio、网络插件、厂商配置包、云桥接源码或二进制。使用者需自行遵守软件与云服务条款。
- [OrcaSlicer](https://github.com/OrcaSlicer/OrcaSlicer) 等上游项目仅作设计参考，不获得本项目的再许可。不得将受 AGPL 约束的代码改标为本项目许可。若存在复制、改写或组合，应先核实适用义务；不能兼容时须从发布范围移除或另获授权。外部调用本身不是权属证明。

## 依赖定位

| 范围 | 组件示例 | 版本依据 |
| --- | --- | --- |
| Go 服务 | Go 标准库、Eclipse Paho MQTT、jlaffaye/ftp、modernc.org/sqlite 及间接依赖 | go.mod、go.sum |
| Web | Vue、Element Plus、Three.js、fflate、gcode-parser、qrcode-terminal（vendor/QRCode，Copyright © 2009 Kazuhiko Arase，MIT） | frontend/package-lock.json |
| H5 | uni-app、Vue、Pinia、wot-design-uni | frontend_h5/package-lock.json |
| 可选切片 | Python 标准库，外部 Bambu Studio CLI | slicer/ |

本清单用于定位依赖，不能替代上游许可原文。二进制包附带的 DEPENDENCY_LICENSES.txt 收集构建环境可取得的版权与许可文本。标记 REVIEW 的项目、传递依赖、静态资源和运行时仍须按实际分发物核验；未完成核验前请勿对外分发二进制包。

## 浏览器组件补充声明

依赖清单基于锁文件生成，也包括仅用于构建、类型检查和其他平台的依赖。下列声明补充 npm 包顶层缺少许可文件或仅提供许可链接的情况。

### safe-area-insets 1.4.1 · ISC

Author: Shengqiang Guo (safe-area-insets)

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

### MIT

- QRCode for JavaScript (`qrcode-terminal/vendor/QRCode`): Copyright (c) 2009 Kazuhiko Arase
- lodash-unified 1.0.3: Jack Works
- @vue/devtools-api 6.6.4: Guillaume Chau

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
