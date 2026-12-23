*** Comments ***
Run by hand: the cRBFS image needs a login on artifacts.rtbrick.com, so CI
does not run these suites. They are skipped when the image is not on the host.


*** Settings ***
Library             OperatingSystem
Library             String
Resource            ../common.robot
Resource            crbfs.resource

Suite Setup         Run Keywords    Skip Without Image    AND    Clab Command    deploy -t ${topology}
Suite Teardown      Run Keywords
...                     Clab Command    destroy -t ${topology} --cleanup
...                     AND    Clab Command    destroy -t ${other-topology} --cleanup


*** Variables ***
${lab-name}             crbfs
${topology}             ${CURDIR}/01-crbfs.clab.yml
${other-topology}       ${CURDIR}/01-crbfs-other.clab.yml
${runtime}              docker
${runtime-cli}          sudo ${runtime}
${auth-dir}             /var/rtbrick/auth
${ssh-opts}             -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5


*** Test Cases ***
Nodes report healthy
    FOR    ${node}    IN    r1    r2
        Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    clab-${lab-name}-${node}
    END

Run options are set
    FOR    ${node}    IN    r1    r2
        ${opts} =    Container Inspect    clab-${lab-name}-${node}
        ...    {{.HostConfig.Privileged}} {{.HostConfig.CgroupnsMode}} {{.HostConfig.Tmpfs}}
        Should Be Equal    ${opts}    true private map[/run: /run/lock: /tmp:]
        ${env} =    Node Command    ${node}    env
        ${host} =    Run    hostname
        Should Contain    ${env}    HOST_OS_HOSTNAME=${host}
    END

Hostname is the container name unless the topology sets one
    ${hostname} =    Node Command    r1    hostname
    Should Be Equal    ${hostname}    clab-${lab-name}-r1
    ${hostname} =    Node Command    r2    hostname
    Should Be Equal    ${hostname}    r2-custom

Topology password logs in
    SSH Login    clab-${lab-name}-r1    Clab-Test-1
    Run Keyword And Expect Error    *    SSH Login    clab-${lab-name}-r1    supervisor
    SSH Login    clab-${lab-name}-r2    supervisor

Host API key directory is bound read-only when the host has it
    ${binds} =    Container Inspect    clab-${lab-name}-r1    {{.HostConfig.Binds}}
    ${has-auth} =    Run Keyword And Return Status    Directory Should Exist    ${auth-dir}
    IF    ${has-auth}
        Should Contain    ${binds}    ${auth-dir}:${auth-dir}:ro
    ELSE
        Should Not Contain    ${binds}    ${auth-dir}
    END

Nodes of the same name in two labs get different MACs
    Clab Command    deploy -t ${other-topology}
    Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    clab-crbfs-other-r1
    ${mac} =    MAC Base    clab-${lab-name}-r1
    ${other} =    MAC Base    clab-crbfs-other-r1
    Should Not Be Equal    ${mac}    ${other}

Restart shuts RBFS down cleanly and the node comes back healthy
    Clab Command    restart -t ${topology} --node r1
    ${logs} =    Run    ${runtime-cli} logs clab-${lab-name}-r1 2>&1
    # systemd halts only after stopping every unit; a killed container never logs it.
    Should Contain    ${logs}    Halting system.
    Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    clab-${lab-name}-r1
    SSH Login    clab-${lab-name}-r1    Clab-Test-1


*** Keywords ***
Clab Command
    [Arguments]    ${args}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} ${args} 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Node Command
    [Arguments]    ${node}    ${command}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} ${command} 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Container Inspect
    [Arguments]    ${container}    ${format}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '${format}' ${container}
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Node Is Healthy
    [Arguments]    ${container}
    ${status} =    Container Inspect    ${container}    {{.State.Health.Status}}
    Should Be Equal    ${status}    healthy

SSH Login
    [Arguments]    ${host}    ${password}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    sshpass -p '${password}' ssh ${ssh-opts} supervisor@${host} hostname </dev/null 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0

MAC Base
    [Arguments]    ${container}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec ${container} cat /platform/platform.json
    Should Be Equal As Integers    ${rc}    0
    ${mac} =    Get Regexp Matches    ${output}    "mac_address_base":"([^"]+)"    1
    Should Not Be Empty    ${mac}
    RETURN    ${mac}[0]
