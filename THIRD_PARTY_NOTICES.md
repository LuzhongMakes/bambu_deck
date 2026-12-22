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
