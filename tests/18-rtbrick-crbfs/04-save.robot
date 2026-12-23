*** Comments ***
Like 01-crbfs.robot, skipped without the image:
containerlab save writes the running config
as the startup config, the next deploy boots from it, reconfigure resets it.


*** Settings ***
Library             OperatingSystem
Resource            ../common.robot
Resource            crbfs.resource

Suite Setup         Run Keywords    Skip Without Image    AND    Clab Command    deploy -t ${topology}
Suite Teardown      Cleanup


*** Variables ***
${lab-name}         crbfs-save
${topology}         ${CURDIR}/04-save.clab.yml
${lab-dir}          ${CURDIR}/clab-${lab-name}
${copy-dir}         ${CURDIR}/clab-${lab-name}-copy
${runtime}          docker
${runtime-cli}      sudo ${runtime}


*** Test Cases ***
Nodes report healthy
    Wait Until Healthy

Save writes the running config to the lab directory
    RBFS Configure    r1    set interface hostif-0/0/1 description changed-by-hand
    Clab Command    save -t ${topology} --copy ${copy-dir}
    ${file} =    Get File    ${lab-dir}/r1/config/startup.cfg
    Should Contain    ${file}    set interface hostif-0/0/1 description changed-by-hand
    Should Not Contain    ${file}    from-topology
    Should Contain    ${file}    set interface hostif-0/0/1 host-if eth1
    Should End With    ${file}    \ncommit\n
    ${file} =    Get File    ${lab-dir}/r2/config/startup.cfg
    Should Contain    ${file}    set system host element-name clab-${lab-name}-r2

Save copies the configs to the given directory
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    sudo find ${copy-dir} -path '*/r1/startup.cfg'
    Should Be Equal As Integers    ${rc}    0
    Should Not Be Empty    ${output}
    ${file} =    Get File    ${output}
    Should Contain    ${file}    description changed-by-hand

A redeploy boots from the saved config
    Clab Command    destroy -t ${topology}
    Clab Command    deploy -t ${topology}
    Wait Until Healthy
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    description changed-by-hand
    Should Not Contain    ${config}    from-topology

A redeploy with reconfigure returns to the topology's config
    Clab Command    deploy -t ${topology} --reconfigure
    Wait Until Healthy
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    description from-topology
    Should Not Contain    ${config}    changed-by-hand


*** Keywords ***
Cleanup
    Clab Command    destroy -t ${topology} --cleanup
    Run    sudo rm -rf ${copy-dir}

Clab Command
    [Arguments]    ${args}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} ${args} 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Wait Until Healthy
    FOR    ${node}    IN    r1    r2
        Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    ${node}
    END

Node Is Healthy
    [Arguments]    ${node}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '{{.State.Health.Status}}' clab-${lab-name}-${node}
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
