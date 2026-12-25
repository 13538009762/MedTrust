# MedTrust 联盟链网络拓扑、链码身份控制与背书策略设计规范

> **学术与架构说明**：  
> 本文档明确区分 **（一）当前容器与脚本已实际落地的 2 组织联盟链部署及链码安全守卫** 与 **（二）面向生产多中心的 3 组织高可用与状态级背书演进蓝图**（对应毕业论文《基于区块链的医疗数据可信共享与访问控制系统》第 4.2 节）。  
> *注：项目运行于 `FabricGatewayService` 真实通道与 `MockLedgerService`（带 `ledger_history.jsonl` 本地持久化）双模驱动下，未连接真实 Fabric 容器网络时自动优雅降级。*

---

## 1. 当前已部署的联盟链双组织网络拓扑 (Actual Deployed Topology)

依据 [deploy/fabric/docker-compose-test-net.yaml](file:///e:/EnglishEncoding/competition/last/MedTrust/deploy/fabric/docker-compose-test-net.yaml) 与 [deploy/fabric/scripts/network.sh](file:///e:/EnglishEncoding/competition/last/MedTrust/deploy/fabric/scripts/network.sh)，当前系统落地拓扑由 **1 个排序节点 + 2 个医疗机构背书节点** 构成，统一接入 `medtrust-fabric-net` 容器网络，并通过命名卷持久化账本数据：

```mermaid
graph TD
    subgraph OrdererGroup["Raft 排序服务 (Ordering Service)"]
        Orderer["orderer.example.com:7050\n(内部 OSN 管理端口 7053 仅限容器内网)"]
    end

    subgraph Channel["统一业务通道: medicalchannel"]
        subgraph Org1["广州第一附属医院 (Org1MSP)"]
            Peer0_Org1["peer0.org1.example.com:7051\n(背书节点 / 锚节点)"]
        end

        subgraph Org2["深圳中心医院 (Org2MSP)"]
            Peer0_Org2["peer0.org2.example.com:9051\n(背书节点 / 锚节点)"]
        end
    end

    Orderer -.->|Raft 出块与通道广播 (TLS)| Peer0_Org1 & Peer0_Org2
```

- **统一通道 (Channel)**：`medicalchannel`
- **链码标识 (Chaincode ID)**：`medical_contract`（Go 1.21，源码见 [chaincode/medical_contract.go](file:///e:/EnglishEncoding/competition/last/MedTrust/chaincode/medical_contract.go)）
- **组织成员身份标识 (MSP)**：
  - `Org1MSP`：广州第一附属医院（`peer0.org1.example.com:7051`）
  - `Org2MSP`：深圳中心医院（`peer0.org2.example.com:9051`）
- **持久化存储卷**：`medtrust-fabric-orderer-data`、`medtrust-fabric-peer0-org1-data`、`medtrust-fabric-peer0-org2-data`

---

## 2. 当前已实现的通道审批与链码身份守卫 (Implemented Controls)

### 2.1 通道级链码审批与默认背书策略
在 [deploy/fabric/scripts/network.sh](file:///e:/EnglishEncoding/competition/last/MedTrust/deploy/fabric/scripts/network.sh#L78-L88) 中，链码 `medical_contract` 采用 Fabric 2.x 生命周期流程：
- 分别以 **`Org1MSP`** 与 **`Org2MSP`** 身份执行 `peer lifecycle chaincode approveformyorg`，并由双 Peer 节点地址（`peer0.org1.example.com:7051`、`peer0.org2.example.com:9051`）联合执行 `commit`；
- 未指定覆盖策略时，默认继承 `medicalchannel` 通道 `/Channel/Application/Endorsement` 的 **MAJORITY** 背书原则（在 2 组织场景下需双组织共同背书或依通道策略提交）。

### 2.2 链码层已落地的身份与状态机安全守卫
在 [chaincode/medical_contract.go](file:///e:/EnglishEncoding/competition/last/MedTrust/chaincode/medical_contract.go) 中已实现以下密码学身份校验与防越权机制：
1. **客户端 X.509 身份强制固化 (`stampIdentityFromContext`)**：  
   每次创建/变更医疗资产、知情授权、急救破窗事件或审计记录时，链码直接从 Fabric `GetClientIdentity()` 提取真实 `MSPID` 与 `ClientID` 写入账本字段，**禁止调用方伪造提交机构或提交人**；
2. **急救破窗初始态与终态不可篡改守卫 (`CreateEmergencyRecord` / `UpdateEmergencyStatus`)**：  
   - 破窗事件上链时强制初始 `Status = PENDING_AUDIT`，防止医生在创建记录时自行标为已审批；
   - 监管审计变更状态时通过 `isAuthorizedEmergencyAuditor` 校验调用方是否为授权监管 MSP（`SupervisorMSP` / `RegulatorMSP` / `AdminMSP`，或携带 Fabric CA 签发 `role=supervisor|admin` ecert 属性的 `Org1MSP` / `Org2MSP` 证书），严禁普通医生或无属性医院证书越权自审；
   - **测试网证书前置条件**：`deploy/fabric/scripts/network.sh` 中的 `Admin@org1.example.com` 仅用于通道创建与链码生命周期部署；真实 Fabric 模式下必须通过 `deploy/fabric/docker-compose-ca.yaml` 与 `deploy/fabric/scripts/issue-supervisor-cert.sh` 签发携带 `role=supervisor:ecert` 属性的 `Supervisor@org1.example.com` 证书，并配置于 `backend/config/config.yaml` 的 `supervisor_cert_path` / `supervisor_key_path`；
   - 终态锁死与**患者异议复审特例**：`CLOSED_VIOLATION` 为绝对不可变终态；`CLOSED_APPROVED` 默认禁止篡改，仅允许系统在患者提出异议时携带 `[PATIENT_OBJECTED_REOPEN]` 前缀且 `punishment` 为空或 `NONE` 的条件下单向重开为 `UNDER_INVESTIGATION`，且单独保留原始创建者并记录 `AuditedByMSPID` / `RevokedByMSPID`；
3. **跨链授权一致性与复合键审计索引**：  
   支持 `CreateAuthorizationRecord`（新建强制 `ACTIVE` 状态及必填字段/枚举校验）与 `RevokeAuthorizationRecord`（按**组织级 MSP 归属** `EndorserMSPID` 或授权监管身份校验撤销权，兼容历史遗留 `Authorization` 键位迁移），并使用复合键 `audit~record~log`（配合游标分页 `QueryAuditLogsPaginated`）实现审计日志防截断检索；`QueryAuditLogs` 系列接口同时保留 `TargetType`、`HospitalID`、`Result`、`Reason`、`EndorserMSPID` 与 `ClientIdentityID` 等完整溯源字段。

---

## 3. Fabric 2.5 链码生命周期部署指令（对齐现有脚本）

在启动 `deploy/fabric/docker-compose-test-net.yaml` 后，实际执行的通道加入与链码生命周期核心指令（等价于 `deploy/fabric/scripts/network.sh`）：

```bash
# 0. 生成创世块并由 Orderer 内部管理接口 (7053) 加入通道
configtxgen -profile medicalchannel -outputBlock medicalchannel.block -channelID medicalchannel
osnadmin channel join --channelID medicalchannel --config-block medicalchannel.block -o orderer.example.com:7053

# 1. 打包链码（清理测试二进制后打包 /tmp/cc_src）
peer lifecycle chaincode package medical_contract.tar.gz \
  --path /tmp/cc_src \
  --lang golang \
  --label medical_contract_1.0

# 2. 在 Org1MSP 与 Org2MSP 安装链码
peer lifecycle chaincode install medical_contract.tar.gz

# 3. Org1MSP 审批链码定义
peer lifecycle chaincode approveformyorg -o orderer.example.com:7050 \
  --ordererTLSHostnameOverride orderer.example.com --tls --cafile $ORDERER_CA \
  --channelID medicalchannel --name medical_contract --version 1.0 \
  --package-id ${PACKAGE_ID} --sequence 1

# 4. Org2MSP 审批链码定义
peer lifecycle chaincode approveformyorg -o orderer.example.com:7050 \
  --ordererTLSHostnameOverride orderer.example.com --tls --cafile $ORDERER_CA \
  --channelID medicalchannel --name medical_contract --version 1.0 \
  --package-id ${PACKAGE_ID} --sequence 1

# 5. 双 Peer 背书提交链码定义至 medicalchannel
peer lifecycle chaincode commit -o orderer.example.com:7050 \
  --ordererTLSHostnameOverride orderer.example.com --tls --cafile $ORDERER_CA \
  --channelID medicalchannel --name medical_contract --version 1.0 --sequence 1 \
  --peerAddresses peer0.org1.example.com:7051 --tlsRootCertFiles $PEER0_ORG1_CA \
  --peerAddresses peer0.org2.example.com:9051 --tlsRootCertFiles $PEER0_ORG2_CA
```

---

## 4. 生产级多中心演进蓝图（未来三组织与状态级背书扩展规划）

> [!NOTE]
> 以下为面向多省市三级医院真实生产推广的**未来架构演进设计（尚未写入当前单机测试网 Compose）**，作为毕业论文多中心扩展方案参考：

1. **三组织 + 3-Orderer Raft 高可用集群**：在现有 `Org1MSP`（广州一院）、`Org2MSP`（深圳中心医院）基础上扩充 `Org3MSP`（珠海人民医院）及独立卫健委监管组织 `SupervisorMSP`，并将排序节点扩展为 3 节点 Raft 共识容灾集群（允许 1 台 Orderer 宕机不中断出块）。
2. **键级动态背书（State-Based Endorsement, SBE）**：通过 Fabric `GetStub().SetStateValidationParameter()` 为不同敏感资产动态绑定独立背书表达式：
   - **日常院内归档**：`OR('Org1MSP.peer', 'Org2MSP.peer', 'Org3MSP.peer')`（单节点快速入账）；
   - **跨机构授权共享**：`AND('Org1MSP.peer', 'Org2MSP.peer')`（数据归属方与调阅方双重背书，任一方单边篡改均在 VSCC 提交校验阶段被标记 `INVALID`）；
   - **卫健监管裁决与破窗复审**：要求 `SupervisorMSP` 参与终审背书，进一步从通道共识层面隔离监管仲裁权。

---
*文档校准：严格区分当前 2 组织已落地实现与未来多中心演进蓝图*  
*编制归属：MedTrust 毕业设计课题研发组*
