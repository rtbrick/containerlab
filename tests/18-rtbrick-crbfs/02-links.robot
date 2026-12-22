*** Comments ***
Fork-only, like 01-crbfs.robot: two linked cRBFS nodes without a startup
config. r1 names its ports the RBFS way, r2 the Linux way.


*** Settings ***
Library             OperatingSystem
Resource            ../common.robot

Suite Setup         Clab Command    deploy -t ${topology}
Suite Teardown      Clab Command    destroy -t ${topology} --cleanup


*** Variables ***
${lab-name}         crbfs-links
${topology}         ${CURDIR}/02-links.clab.yml
${bad-topology}     ${CURDIR}/02-bad-name.clab.yml
${runtime}          docker
${runtime-cli}      sudo ${runtime}


*** Test Cases ***
Nodes report healthy
    FOR    ${node}    IN    r1    r2
        Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    ${node}
    END

Default startup config gives every linked port its Linux interface
    FOR    ${node}    IN    r1    r2
        ${config} =    RBFS CLI    ${node}    show config set
        Should Contain    ${config}    set system load-last-config true
        Should Contain    ${config}    set system web-gui admin-state enable
        Should Contain    ${config}    set system host element-name clab-${lab-name}-${node}
        Should Contain    ${config}    set interface hostif-0/0/0 host-if hostif-0-0-0
        Should Contain    ${config}    set interface hostif-0/0/1 host-if hostif-0-0-1
    END

Linked ports are up in RBFS
    FOR    ${node}    IN    r1    r2
        Wait Until Keyword Succeeds    60s    3s    Ports Are Up    ${node}
    END

Linked nodes ping each other over IPv4 and IPv6
    # Documentation prefixes (RFC 5737, RFC 3849), set on top of the default config.
    RBFS Configure    r1
    ...    set interface hostif-0/0/0 unit 0 address ipv4 192.0.2.1/24
    ...    set interface hostif-0/0/0 unit 0 ipv6-admin-status up
    ...    set interface hostif-0/0/0 unit 0 address ipv6 2001:db8::1/64
    RBFS Configure    r2
    ...    set interface hostif-0/0/0 unit 0 address ipv4 192.0.2.2/24
    ...    set interface hostif-0/0/0 unit 0 ipv6-admin-status up
    ...    set interface hostif-0/0/0 unit 0 address ipv6 2001:db8::2/64
    # ARP and IPv6 duplicate address detection need a moment.
    FOR    ${address}    IN    192.0.2.2    2001:db8::2
        Wait Until Keyword Succeeds    30s    2s    Ping Succeeds    r1    ${address}
    END
    FOR    ${address}    IN    192.0.2.1    2001:db8::1
        Wait Until Keyword Succeeds    30s    2s    Ping Succeeds    r2    ${address}
    END

Inspect shows the RBFS name of a port
    ${output} =    Clab Command    inspect interfaces -t ${topology} --format json
    Should Contain    ${output}    "alias": "hostif-0/0/0"

CLI changes survive a node restart
    RBFS Configure    r1    set interface hostif-0/0/0 description kept
    Clab Command    restart -t ${topology} --node r1
    Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    r1
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    set interface hostif-0/0/0 description kept
    # Healthy comes before RBFS lists its ports again after a restart.
    Wait Until Keyword Succeeds    60s    3s    Ports Are Up    r1

Interface names other than data ports fail the deploy
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} deploy -t ${bad-topology} 2>&1
    Log    ${output}
    Should Not Be Equal As Integers    ${rc}    0
    Should Contain    ${output}    interface name "eth1" is not a cRBFS data port
    Should Contain    ${output}    expected hostif-X/Y/Z or hostif-X-Y-Z


*** Keywords ***
Clab Command
    [Arguments]    ${args}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} ${args} 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Node Is Healthy
    [Arguments]    ${node}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '{{.State.Health.Status}}' clab-${lab-name}-${node}
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    Should Be Equal    ${output}    healthy

RBFS CLI
    [Documentation]    Runs one RBFS CLI command as supervisor. The CLI does not
    ...    run as root and needs SSH_SESSION_ID, which an SSH login sets.
    [Arguments]    ${node}    ${command}    ${mode}=-n -1
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} runuser -u supervisor -- env -C /home/supervisor HOME=/home/supervisor USER=supervisor SSH_SESSION_ID=clab-test cli ${mode} ${command} </dev/null 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

RBFS Configure
    [Documentation]    Sets the lines and commits them, in config mode from a file.
    [Arguments]    ${node}    @{lines}
    ${quoted} =    Set Variable    ${EMPTY}
    FOR    ${line}    IN    @{lines}
        ${quoted} =    Catenate    ${quoted}    "${line}"
    END
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} sh -c 'printf "%s\\n" ${quoted} commit > /tmp/clab-test.cfg && chmod 644 /tmp/clab-test.cfg'
    Should Be Equal As Integers    ${rc}    0
    ${output} =    RBFS CLI    ${node}    /tmp/clab-test.cfg    mode=-m cfg -F
    Should Not Contain    ${output}    error

Ping Succeeds
    [Arguments]    ${node}    ${address}
    ${output} =    RBFS CLI    ${node}    ping ${address} count 3
    Should Match Regexp    ${output}    \\b[1-9]\\d* received

Ports Are Up
    [Arguments]    ${node}
    ${output} =    RBFS CLI    ${node}    show interface summary
    Should Match Regexp    ${output}    hostif-0/0/0\\s+Up\\s+Up\\s+Up
    Should Match Regexp    ${output}    hostif-0/0/1\\s+Up\\s+Up\\s+Up
