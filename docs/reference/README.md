# Reference Documents

This index lists the inverter and battery manuals and protocol documents used
to validate the register mappings. The documents remain the property of their
publishers and are not covered by this repository's license, so the
files are not kept here: they live in the private `solargo-reference`
repository, under the path in the File column. Where the publisher offers a
document for download, the Source column links to it; the SHA-256 identifies the exact file
the mappings were checked against.

To check a downloaded copy:

```bash
sha256sum <file>
```

## Documents

| File | Applies to | Source | SHA-256 |
| --- | --- | --- | --- |
| `inverters/SRNE_SPI_H3P_User_Manual_V1.0.pdf` | SPI-8K-H3P, SPI-10K-H3P, and SPI-12K-H3P, the ASP SH3 under another name; profile `srne/asp_sh3`. This is the hardware manual for the validated `srne-002` installation. | Third-party copy | `0ef9a356b49ced06f9886237eca2a5a0d27dff77f0fbe3cfc9080439eb25b7af` |
| `inverters/SRNE_HESP_SH3_User_Manual_V1.4.pdf` | HESP4880SH3, HESP48100SH3, and HESP48120SH3. This is a related hybrid/on-grid platform, not the SPI H3P hardware manual. | [SRNE download](https://www.srnesolar.com/userfiles/files/2026/06/10/SRNE_HESP_48V_8-12K%20SH3%20series_EU_Three-phase_Solar%20Hybrid%20Inverter_User%20Manual_V1.4%5B20250704%5D.pdf) | `648517b7c554f366ad200f8644e613d05606ed05f79bb7cebece2cec346cebc1` |
| `inverters/SRNE_ASF series_48V_8-10kW_230V single phase_solar charger inverter_usermanual_1.8.pdf` | ASF4880S180-H and ASF48100S200-H single-phase off-grid inverters, profile `srne/asp`. | Supplied by the project owner | `f67e3ce8e8d653b2cbb96790269e0523c6582ead9b7eaaa0955398261c75ff15` |
| `inverters/SRNE_ASP series_48V_8-10kW_230V single phase_solar storage inverter_usermanual_V1.6.pdf` | ASP4880S180-H and ASP48100S200-H single-phase off-grid inverters, profile `srne/asp`. | Supplied by the project owner | `c49a59db9a7ecc0fb54aeaa3478e132c2fc62baf5df912aa29c417dd5f1314a0` |
| `inverters/SRNE_ASP_SH3_three-phase_8-12kW_User_Manual_V1.4.pdf` | ASP4880SH3, ASP48100SH3 and ASP48120SH3 three-phase off-grid inverters, profile `srne/asp_sh3`; same datasheet as the SPI H3P. | [SRNE download](https://www.srnesolar.com/userfiles/files/2026/01/05/SRNE_ASP%20series_EU_Three-phase_8-12kW_All-in-one%20solar%20charge%20Inverter_Usermanual_V1(1).pdf) | `e7c9848495e7bdf02b230704b06edc7cac8d4ffd265abffe5097d12718af04a4` |
| `inverters/SRNE_ASP_single-phase_8-12kW_User_Manual_V1.9.pdf` | ASP4880S180-H, ASP48100S200-H and ASP48120S200-H single-phase off-grid inverters, profile `srne/asp`; adds the 12 kW model. | [SRNE download](https://www.srnesolar.com/userfiles/files/2026/09/21/SRNE_ASP%20series_ASP48100S200-H(8-12kW)_EU_Solar%20storage%20inverter_User%20Manual_EN_V1.9[20260821].pdf) | `80d58296afa49c668090c6c8c395a534ed6e3add8dceb62005d44b70e8bdb674` |
| `inverters/srne-modbus-V1.96.pdf` | SRNE energy storage inverter Modbus protocol V1.96. | Supplied by the project owner | `5f0dcbd8fd990aa50aad701f42d6741d66cb9cb3efcbacdbd8250831a5a2b385` |
| `inverters/srne-modbus-V2.07.pdf` | SRNE energy storage inverter Modbus protocol V2.07, the newest reference; used for the ASF/ASP phase C mapping. | Supplied by the project owner | `59b2c1b59538b01085a3c99c1be67c6411bb4f819226a752967879dc9d2c7ddd` |
| `inverters/Deye.Modbus.protocol.V118.pdf` | Deye Modbus RTU Protocol V118 for single-phase hybrid, string and micro inverters; profile `deye/sg_lp1`. | [Third-party copy](https://github.com/user-attachments/files/16597960/Deye.Modbus.protocol.V118.pdf) | `7444d2ef7dee282d5dbc734e73d6792788bc8a323ca532c8202d8d5f976b3717` |
| `inverters/MODBUS.RTU.V105.4-20240814.pdf` | Deye MODBUS RTU protocol V105.4 for three-phase storage inverters, low and high voltage; profile `deye/sg_lp3`. | [Third-party copy](https://github.com/user-attachments/files/22990113/MODBUS.RTU.V105.4-20240814.pdf) | `0bc70992367d38c359d08ffc46594d599bda49a242f093df4847e8f1e3c6c192` |
| `inverters/Modbus.RTU.Protocol.V2.14-1.xlsx` | "Modbus RTU Protocol" V2.14 for single-phase, three-phase and off-grid inverters, in Chinese; names no maker. Profile `sandisolar/offgrid`, not verified on hardware. | Supplied by the project owner | `7fc8709380367486f964ca403d9f81770fc1c8352d547f0149c048b54a83af83` |
| `inverters/SRNE_Modbus_Protocol_V1.92.pdf` | General SRNE energy storage inverter register reference. Firmware-specific behavior must still be validated on hardware. | Third-party copy | `e1d9ab4fd75881e2870b75daea1ece8ef89d6aee5a9d97084ae9affc9d91e8d6` |
| `inverters/Voltronic-HS-MS-MSX-RS232-Protocol-20140822.pdf` | Voltronic protocol 30 (PI30) for the Axpert HS, MS and MSX; package `internal/pi30`, not verified on hardware. | [Third-party copy](https://www.solarweb.net/forosolar/attachments/fotovoltaica-sistemas-aislados-la-red/15970d1485261194-aicc-axpert-inverter-control-center-mejor-software-nuestros-inversores-pips-axpert-hs_ms_msx_rs232_protocol_20140822_after_current_upgrade.pdf) | `fb394987ecd5a2f23962cacde6c70066451208517e62ffda72585f1378ce1cb5` |
| `inverters/Voltronic-Axpert-KS-MKS-V-KING-RS232-Protocol-20180104.pdf` | The same protocol for the Axpert KS, MKS, V and KING; package `internal/pi30`, not verified on hardware. | [Third-party copy](https://www.holzheizer-forum.de/attachment/28332-axpert-ks-mks-v-king-rs232-protocol-20180104-pdf/) | `4ef5ffeb7dd1d22af4e671d8c673b8857284106f4262d001547f62d5635c201c` |
| `inverters/Voltronic-PIP-GK-MK-Protocol-20190724.pdf` | The same protocol for the PIP-GK and PIP-MK; package `internal/pi30`, not verified on hardware. | [Third-party copy](https://www.solarweb.net/forosolar/attachments/fotovoltaica-sistemas-aislados-la-red/23490d1604956291-nodered-conexion-axperts-voltronics-puerto-usb-king_product-application_pdf-20190724092401-8519-pip-gk-mk-protocol.pdf) | `c0f2745cd7f89aee674d9434ffeaaf7db40434cf1c736c772b85a57acc134b7e` |
| `inverters/Voltronic-Axpert-MAX-Communication-Protocol-20200717.pdf` | The same protocol for the Axpert MAX (HV 7.2 kW, LV 5 kW), with a second PV input; package `internal/pi30`, not verified on hardware. | Supplied by the project owner, from [smartphoton.ch](https://www.smartphoton.ch/wp-content/uploads/2022/10/MAX-Communication-Protocol-for-HV7.2k-LV5k-V00-20200717.pdf) | `a7efa9ae615ceac9e9ad52f8f8bca70fbfb3f77bdb6908a33883e38095f6eea4` |
| `inverters/Voltronic-Axpert-MKS-II-III-IV-RS232-Protocol-20201109.pdf` | The same protocol for the Axpert MKS II, III and IV, VM II and III, KING and MAX, with the energy totals and a list of model numbers; package `internal/pi30`, not verified on hardware. | Supplied by the project owner | `253b0e1bbfbebfb866586da64bb0ae2726881d068fc559ca20ed4a818e322b1f` |
| `inverters/Voltronic-Axpert-MAX-Communication-Protocol-20210203.pdf` | A later edition for the Axpert MAX of 24 V and 48 V, with the energy totals; package `internal/pi30`, not verified on hardware. | Supplied by the project owner | `42b0d75896dee0f94c0f3936be2aab9c8ae04878eb31ddd193c987d95272180d` |
| `inverters/Voltronic-Axpert-MAX-II-VM-IV-MKS-IV-Communication-Protocol-20210804.pdf` | The same protocol for the Axpert MAX II, VM IV and MKS IV; package `internal/pi30`, not verified on hardware. | Supplied by the project owner | `e9c28449b76abfcee9c580af71ea35e2a7dd180a7c33912573a0e1902272a3e4` |

### Battery documents

These documents back the `rfn/bms` and `seplos/bms_v3` Modbus profiles; see
[`../DEVICES.md`](../DEVICES.md#battery-modes).

| File | Applies to | Source | SHA-256 |
| --- | --- | --- | --- |
| `batteries/RS485_Modbus_RFN BMS Modbus Protocol for RS485 V1.3_En(20240322).pdf` | RFN BMS Modbus protocol V1.3, used by the GSL Energy GSL051100A and GSL-W-A16K packs; profile `rfn/bms`. | Supplied by the project owner | `ce2db0c00a9f9cedaeea276cb8accf14df492c306cd4a56039994eb267eeeebf` |
| `batteries/GSL051100A-B-GBP2 User Manual.pdf` | GSL Energy GSL051100A-B-GBP2 51.2 V 100 Ah pack. | Supplied by the project owner | `f530144303bcfb0d27099ec0ea0d93b7a3d122bf277f9725699dd14ec2cae30e` |
| `batteries/SEPLOS BMS Modbus-RTU Protocol.pdf` | Seplos BMS V3 Modbus-RTU protocol V0.3; profiles `seplos/bms_v3` and `seplos/bms_v3_listen`. | Supplied by the project owner | `abba2025fa3bf7e7cba67a6d1a74fa4af0d53991c0d243669bff3df10909daa5` |
| `batteries/SEPLOS_POLO_L.pdf` | Seplos POLO L 51.2 V 200 Ah pack specification, including RS485 and parallel connection. | Supplied by the project owner | `f6e7cc08a0ef0d057c9be2fac654c291348b133cb638f27fdc9e44f5836e95e3` |
| `batteries/JBD-Universal-Protocol-V12.pdf` | JBD (Jiabaida) software board universal protocol V12 for RS485, RS232 and UART, not Modbus; package `internal/jbd`, not verified on hardware. | [JBD download](https://cdn-files.myshopline.com/file/store/1777805905342/jbd-bms-universal-protocol-rs485-rs232-uart-communication-specification-pdf.pdf) | `e445456ae7c551eaf0ecf491d1de0751f23446ebbe777a2a55ab0942b0cd9a92` |
| `batteries/JBD-Protocol-V4-Bluetooth.pdf` | The same protocol in the older version V4, with the UUIDs of the BMS's Bluetooth module; package `internal/jbd`, not verified on hardware. | [Jiabaida BMS files](https://jiabaida-bms.com/pages/download-files) | `3ba13c2cb4a5960a64dd4fe6cb433c0cb524444b38d58fa1af9351cab96045cb` |
| `batteries/JK-BMS-RS485-Modbus-Protocol-V1.1.pdf` | JK (Jikong) BMS RS485 Modbus general protocol V1.1, in Chinese; profiles `jk/pb` and `jk/pb_listen`, read on JK-PB2A20P batteries. | [Jikong download](https://jkbmstech.com/download) | `b9b3f1e417017cff32ec112b6238663204133bb551a1a4a88c9d139c16d22739` |
| `batteries/PACE-BMS-Modbus-Protocol-for-RS485-V1.3-20170627.pdf` | PACE BMS Modbus protocol for RS485 V1.3; profile `pace/bms`, not verified on hardware. | [Third-party copy](https://github.com/syssi/esphome-pace-bms/blob/main/docs/PACE-BMS-Modbus-Protocol-for-RS485-V1.3-20170627.pdf) | `2aee34db485aad190f039bc314ff82896692c739513263d9f2a1a5c9bf34dc16` |
| `batteries/PACE-BMS-RS485-communication-protocol-20180615.pdf` | PACE BMS ASCII protocol 2.5 over RS485; package `internal/pace`, not verified on hardware. | [Third-party copy](https://github.com/syssi/esphome-pace-bms/blob/main/docs/PACE-BMS-RS485-communication-protocol-20180615.pdf) | `6c5c235f933c65ffc26c2de18f5aebc7ebed979af1c1b4843b598f7d666890da` |
| `batteries/PACE-BMS-RS232-communication-protocol-20180705.pdf` | The same protocol over RS232, where the master tells of the other batteries; package `internal/pace`, not verified on hardware. | [Third-party copy](https://github.com/syssi/esphome-pace-bms/blob/main/docs/PACE-BMS-RS232-communication-protocol-20180705.pdf) | `d6ae179e2abf9127f03c756453437a46d746ff53a78d362eb6468b8fcf216387` |

The SRNE Modbus Protocol V1.96 was used to identify the SPI H3P RTC (`0x020C-0x020E`) and timed utility-charge
registers (`0xE026-0xE02C`). These addresses were subsequently checked against
the live `srne-002` inverter.

## Model Boundary

The ASP SH3 (SPI H3P) and HESP SH3 families share telemetry and configuration
concepts, but they are not interchangeable:

- ASP SH3, sold also as SPI H3P, is an off-grid storage inverter with AC IN
  and AC OUT. It supports utility bypass and utility battery charging without
  exporting energy.
- HESP SH3 is a hybrid/on-grid inverter with external CT support, grid export,
  anti-backflow modes, and separate on-grid configuration.

Do not apply HESP grid-export settings to an ASP SH3 (SPI H3P) unit merely because a
register responds. Shared firmware may expose values that are not valid for the
installed power stage or wiring topology.
