param(
    [switch]$KeepRunning
)

$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..\..")
$FabricDir = Join-Path $RepoRoot "deploy\fabric"
$ComposeCA = Join-Path $FabricDir "docker-compose-ca.yaml"
$RootCACert = Join-Path $FabricDir "crypto-config\peerOrganizations\org1.example.com\ca\ca.org1.example.com-cert.pem"
$RootCAKey = Join-Path $FabricDir "crypto-config\peerOrganizations\org1.example.com\ca\priv_sk"
$IssuedMSP = Join-Path $FabricDir "ca-data\org1\issued\Supervisor@org1.example.com\msp"
$DeployTargetMSP = Join-Path $FabricDir "crypto-config\peerOrganizations\org1.example.com\users\Supervisor@org1.example.com\msp"
$BackendTargetMSP = Join-Path $RepoRoot "backend\fabric_crypto\peerOrganizations\org1.example.com\users\Supervisor@org1.example.com\msp"

if (-not (Test-Path $RootCACert) -or -not (Test-Path $RootCAKey)) {
    throw "Missing Org1 root CA cert/key under $FabricDir\crypto-config\peerOrganizations\org1.example.com\ca"
}

Write-Host ">>> [Route A] Checking medtrust-fabric-net Docker network..."
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
docker network inspect medtrust-fabric-net *> $null
if ($LASTEXITCODE -ne 0) {
    docker network create medtrust-fabric-net | Out-Null
}

# Ensure hyperledger/fabric-ca:1.5 image exists (with mirror fallback for CN networks)
docker image inspect hyperledger/fabric-ca:1.5 *> $null
if ($LASTEXITCODE -ne 0) {
    Write-Host ">>> [Route A] Pulling hyperledger/fabric-ca:1.5 image..."
    $pulled = $false
    foreach ($img in @("hyperledger/fabric-ca:1.5", "docker.m.daocloud.io/hyperledger/fabric-ca:1.5")) {
        docker pull $img
        if ($LASTEXITCODE -eq 0) {
            if ($img -ne "hyperledger/fabric-ca:1.5") {
                docker tag $img hyperledger/fabric-ca:1.5
            }
            $pulled = $true
            break
        }
    }
    if (-not $pulled) {
        $ErrorActionPreference = $prevEAP
        throw "Failed to pull hyperledger/fabric-ca:1.5"
    }
}

Write-Host ">>> [Route A] Starting on-demand Fabric CA (ca.org1.example.com) reusing Org1 root key..."
docker compose -p medtrust-fabric-ca -f $ComposeCA up -d
$upExit = $LASTEXITCODE
$ErrorActionPreference = $prevEAP
if ($upExit -ne 0) {
    throw "Failed to start ca.org1.example.com"
}

try {
    $healthy = $false
    for ($i = 0; $i -lt 30; $i++) {
        $ErrorActionPreference = "Continue"
        $status = docker inspect -f "{{.State.Health.Status}}" ca.org1.example.com 2>$null
        $ErrorActionPreference = $prevEAP
        if ($status -eq "healthy") {
            $healthy = $true
            break
        }
        Start-Sleep -Seconds 1
    }
    if (-not $healthy) {
        $ErrorActionPreference = "Continue"
        docker logs --tail 50 ca.org1.example.com
        $ErrorActionPreference = $prevEAP
        throw "ca.org1.example.com did not become healthy in time"
    }

    Write-Host ">>> [Route A] Issuing Supervisor@org1.example.com certificate via fabric-ca-client..."
    $ErrorActionPreference = "Continue"
    docker exec ca.org1.example.com sh /scripts/issue-supervisor-cert.sh
    $execExit = $LASTEXITCODE
    $ErrorActionPreference = $prevEAP
    if ($execExit -ne 0) {
        throw "fabric-ca-client issuance failed"
    }

    if (-not (Test-Path (Join-Path $IssuedMSP "signcerts\Supervisor@org1.example.com-cert.pem"))) {
        throw "Issued certificate not found at $IssuedMSP"
    }

    foreach ($target in @($DeployTargetMSP, $BackendTargetMSP)) {
        Write-Host ">>> [Route A] Syncing Supervisor MSP -> $target"
        if (Test-Path $target) {
            Remove-Item -Recurse -Force $target
        }
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $target) | Out-Null
        Copy-Item -Recurse -Force $IssuedMSP $target
    }

    $certFile = Join-Path $DeployTargetMSP "signcerts\Supervisor@org1.example.com-cert.pem"
    $opensslCmd = Get-Command openssl -ErrorAction SilentlyContinue
    if ($opensslCmd) {
        Write-Host ">>> [Route A] Verifying X.509 certificate chain and Fabric ABAC OID (1.2.3.4.5.6.7.8.1)..."
        $ErrorActionPreference = "Continue"
        $verifyOut = (& $opensslCmd.Source verify -CAfile $RootCACert $certFile 2>&1) -join "`n"
        $verifyExit = $LASTEXITCODE
        $x509Text = (& $opensslCmd.Source x509 -in $certFile -text -noout 2>&1) -join "`n"
        $x509Exit = $LASTEXITCODE
        $ErrorActionPreference = $prevEAP

        if ($verifyExit -ne 0) {
            throw "openssl verify failed: $verifyOut"
        }
        Write-Host "    $verifyOut"
        if ($x509Exit -ne 0) {
            throw "openssl x509 parse failed"
        }
        if ($x509Text -notmatch "1\.2\.3\.4\.5\.6\.7\.8\.1") {
            throw "Issued certificate missing Fabric attribute OID 1.2.3.4.5.6.7.8.1"
        }
        if ($x509Text -notmatch '"role"\s*:\s*"supervisor"') {
            throw "Issued certificate missing role=supervisor attribute"
        }
        Write-Host ">>> [OK] Verified OID 1.2.3.4.5.6.7.8.1 and role=supervisor in $certFile"
    }
}
finally {
    if (-not $KeepRunning) {
        Write-Host ">>> [Route A] Stopping on-demand Fabric CA container (zero idle memory footprint)..."
        $ErrorActionPreference = "Continue"
        docker compose -p medtrust-fabric-ca -f $ComposeCA down *> $null
        $ErrorActionPreference = $prevEAP
    }
}
