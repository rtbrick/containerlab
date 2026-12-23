*** Comments ***
Like 01-crbfs.robot, skipped without the image:
user startup configs, partial and full,
templated, and broken.


*** Settings ***
Library             OperatingSystem
Resource            ../common.robot
Resource            crbfs.resource

Suite Setup         Run Keywords    Skip Without Image    AND    Clab Command    deploy -t ${topology}
Suite Teardown      Clab Command    destroy -t ${topology} --cleanup


*** Variables ***
${lab-name}         crbfs-configs
${topology}         ${CURDIR}/03-configs.clab.yml
${lab-dir}          ${CURDIR}/clab-${lab-name}
${runtime}          docker
${runtime-cli}      sudo ${runtime}


*** Test Cases ***
Nodes with a valid config report healthy
    FOR    ${node}    IN    r1    r2    r3
        Wait Until Keyword Succeeds    300s    5s    Node Health Is    ${node}    healthy
    END

Partial config is added to the default config
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    set system load-last-config true
    Should Contain    ${config}    set interface hostif-0/0/1 host-if eth1
    Should Contain    ${config}    set interface hostif-0/0/1 unit 0 address ipv4 192.0.2.1/24
    # A partial is copied as is, its own commit line too (r2's has one); the
    # image drops commit lines and commits once, at the end.
    ${file} =    Get File    ${lab-dir}/r2/config/startup.cfg
    Should Match Regexp    ${file}    address ipv6 2001:db8::2/64\\ncommit\\ncommit\\n$

Templates in a startup config are rendered
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    set interface hostif-0/0/1 description to-r2-from-r1

Nodes with partial configs ping each other
    FOR    ${address}    IN    192.0.2.2    2001:db8::2
        Wait Until Keyword Succeeds    30s    2s    Ping Succeeds    r1    ${address}
    END
    FOR    ${address}    IN    192.0.2.1    2001:db8::1
        Wait Until Keyword Succeeds    30s    2s    Ping Succeeds    r2    ${address}
    END

Full config replaces the default config
    ${config} =    RBFS CLI    r3    show config set
    Should Contain    ${config}    set system host element-name full-config-r3
    Should Not Contain    ${config}    load-last-config

Broken config commits nothing and the node turns unhealthy
    # Needs the image's error check that works with HOST_OS_HOSTNAME in the CLI
    # prompt; older images commit up to the bad line.
    Wait Until Keyword Succeeds    120s    5s    Startup Config Failed    r4
    ${config} =    RBFS CLI    r4    show config set
    Should Not Contain    ${config}    element-name
    Should Not Contain    ${config}    host-if
    # Failed checks count only after the image's start period of 180s.
    Wait Until Keyword Succeeds    300s    10s    Node Health Is    r4    unhealthy


*** Keywords ***
Clab Command
    [Arguments]    ${args}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} ${args} 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Node Health Is
    [Arguments]    ${node}    ${status}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '{{.State.Health.Status}}' clab-${lab-name}-${node}
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    Should Be Equal    ${output}    ${status}

Startup Config Failed
    [Arguments]    ${node}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} systemctl is-failed clab-startup-config.service
    Log    ${output}
    Should Be Equal    ${output}    failed

RBFS CLI
    [Documentation]    Runs one RBFS CLI command as supervisor. The CLI does not
    ...    run as root and needs SSH_SESSION_ID, which an SSH login sets.
    [Arguments]    ${node}    ${command}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} runuser -u supervisor -- env -C /home/supervisor HOME=/home/supervisor USER=supervisor SSH_SESSION_ID=clab-test cli -n -1 ${command} </dev/null 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Ping Succeeds
    [Arguments]    ${node}    ${address}
    ${output} =    RBFS CLI    ${node}    ping ${address} count 3
    Should Match Regexp    ${output}    \\b[1-9]\\d* received
