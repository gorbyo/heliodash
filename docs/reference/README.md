# Reference Documents

This directory keeps the inverter and battery manuals and protocol documents
used to validate register mappings. The documents remain the property of their
respective publishers and are not covered by this repository's Apache-2.0
license.

## Documents

| File | Applies to | Source | SHA-256 |
| --- | --- | --- | --- |
| [`inverters/SRNE_SPI_H3P_User_Manual_V1.0.pdf`](inverters/SRNE_SPI_H3P_User_Manual_V1.0.pdf) | SPI-8K-H3P, SPI-10K-H3P, and SPI-12K-H3P, the ASP SH3 under another name; profile `asp_sh3`. This is the hardware manual for the validated `srne-002` installation. | [Original download](https://cdn-files.myshopline.com/file/store/1665806659085/SPI-8-12K-H3P-series-Three-phase-8-12kW-EU-Usermanual-V1-0.pdf) | `0ef9a356b49ced06f9886237eca2a5a0d27dff77f0fbe3cfc9080439eb25b7af` |
| [`inverters/SRNE_HESP_SH3_User_Manual_V1.4.pdf`](inverters/SRNE_HESP_SH3_User_Manual_V1.4.pdf) | HESP4880SH3, HESP48100SH3, and HESP48120SH3. This is a related hybrid/on-grid platform, not the SPI H3P hardware manual. | [SRNE download](https://www.srnesolar.com/userfiles/files/2026/06/10/SRNE_HESP_48V_8-12K%20SH3%20series_EU_Three-phase_Solar%20Hybrid%20Inverter_User%20Manual_V1.4%5B20250704%5D.pdf) | `648517b7c554f366ad200f8644e613d05606ed05f79bb7cebece2cec346cebc1` |
| [`inverters/SRNE_ASF series_48V_8-10kW_230V single phase_solar charger inverter_usermanual_1.8.pdf`](<inverters/SRNE_ASF series_48V_8-10kW_230V single phase_solar charger inverter_usermanual_1.8.pdf>) | ASF4880S180-H and ASF48100S200-H single-phase off-grid inverters, profile `asp`. | Supplied by the project owner | `f67e3ce8e8d653b2cbb96790269e0523c6582ead9b7eaaa0955398261c75ff15` |
| [`inverters/SRNE_ASP series_48V_8-10kW_230V single phase_solar storage inverter_usermanual_V1.6.pdf`](<inverters/SRNE_ASP series_48V_8-10kW_230V single phase_solar storage inverter_usermanual_V1.6.pdf>) | ASP4880S180-H and ASP48100S200-H single-phase off-grid inverters, profile `asp`. | Supplied by the project owner | `c49a59db9a7ecc0fb54aeaa3478e132c2fc62baf5df912aa29c417dd5f1314a0` |
| [ASP SH3 manual V1.4](https://www.srnesolar.com/userfiles/files/2026/01/05/SRNE_ASP%20series_EU_Three-phase_8-12kW_All-in-one%20solar%20charge%20Inverter_Usermanual_V1(1).pdf), not kept here | ASP4880SH3, ASP48100SH3 and ASP48120SH3 three-phase off-grid inverters, profile `asp_sh3`; same datasheet as the SPI H3P. | SRNE download | `e7c9848495e7bdf02b230704b06edc7cac8d4ffd265abffe5097d12718af04a4` |
| [ASP manual V1.9](https://www.srnesolar.com/userfiles/files/2026/09/21/SRNE_ASP%20series_ASP48100S200-H(8-12kW)_EU_Solar%20storage%20inverter_User%20Manual_EN_V1.9[20260821].pdf), not kept here | ASP4880S180-H, ASP48100S200-H and ASP48120S200-H single-phase off-grid inverters, profile `asp`; adds the 12 kW model. | SRNE download | `80d58296afa49c668090c6c8c395a534ed6e3add8dceb62005d44b70e8bdb674` |
| [`inverters/srne-modbus-V1.96.pdf`](inverters/srne-modbus-V1.96.pdf) | SRNE energy storage inverter Modbus protocol V1.96. | Supplied by the project owner | `5f0dcbd8fd990aa50aad701f42d6741d66cb9cb3efcbacdbd8250831a5a2b385` |
| [`inverters/srne-modbus-V2.07.pdf`](inverters/srne-modbus-V2.07.pdf) | SRNE energy storage inverter Modbus protocol V2.07, the newest reference; used for the ASF/ASP phase C mapping. | Supplied by the project owner | `59b2c1b59538b01085a3c99c1be67c6411bb4f819226a752967879dc9d2c7ddd` |
| [`inverters/SRNE_Modbus_Protocol_V1.92.pdf`](inverters/SRNE_Modbus_Protocol_V1.92.pdf) | General SRNE energy storage inverter register reference. Firmware-specific behavior must still be validated on hardware. | [Archived download](https://myhomethings.eu/wp-content/uploads/2024/04/SRNE_ModBus_Protokoll_V1.92.pdf) | `e1d9ab4fd75881e2870b75daea1ece8ef89d6aee5a9d97084ae9affc9d91e8d6` |

### Battery documents

These documents back the `rfn_bms` and `seplos_bms_v3` Modbus profiles; see
[`../DEVICES.md`](../DEVICES.md#battery-modes).

| File | Applies to | Source | SHA-256 |
| --- | --- | --- | --- |
| [`batteries/RS485_Modbus_RFN BMS Modbus Protocol for RS485 V1.3_En(20240322).pdf`](<batteries/RS485_Modbus_RFN BMS Modbus Protocol for RS485 V1.3_En(20240322).pdf>) | RFN BMS Modbus protocol V1.3, used by the GSL Energy GSL051100A and GSL-W-A16K packs; profile `rfn_bms`. | Supplied by the project owner | `ce2db0c00a9f9cedaeea276cb8accf14df492c306cd4a56039994eb267eeeebf` |
| [`batteries/GSL051100A-B-GBP2 User Manual.pdf`](<batteries/GSL051100A-B-GBP2 User Manual.pdf>) | GSL Energy GSL051100A-B-GBP2 51.2 V 100 Ah pack. | Supplied by the project owner | `f530144303bcfb0d27099ec0ea0d93b7a3d122bf277f9725699dd14ec2cae30e` |
| [`batteries/SEPLOS BMS Modbus-RTU Protocol.pdf`](<batteries/SEPLOS BMS Modbus-RTU Protocol.pdf>) | Seplos BMS V3 Modbus-RTU protocol V0.3; profile `seplos_bms_v3`. | Supplied by the project owner | `abba2025fa3bf7e7cba67a6d1a74fa4af0d53991c0d243669bff3df10909daa5` |
| [`batteries/SEPLOS_POLO_L.pdf`](batteries/SEPLOS_POLO_L.pdf) | Seplos POLO L 51.2 V 200 Ah pack specification, including RS485 and parallel connection. | Supplied by the project owner | `f6e7cc08a0ef0d057c9be2fac654c291348b133cb638f27fdc9e44f5836e95e3` |

The newer [SRNE Modbus Protocol V1.96 archive](https://github.com/HotNoob/PythonProtocolGateway/blob/main/documentation/3rdparty/protocols/SRNE.Solar.Charge.Inverter.MODBUS.Protocol1.96.pdf)
was used to identify the SPI H3P RTC (`0x020C-0x020E`) and timed utility-charge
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
