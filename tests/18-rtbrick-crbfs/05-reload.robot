*** Comments ***
Like 01-crbfs.robot, skipped without the image:
the image's reload applies an edited startup
config to a running node, without a reboot. Needs an image with
`clab-startup-config.sh --reload`; set CRBFS_IMAGE to use another image.


*** Settings ***
Library             OperatingSystem
Resource            ../common.robot
Resource            crbfs.resource

Suite Setup         Run Keywords    Skip Without Image    AND    Clab Command    deploy -t ${topology}
Suite Teardown      Clab Command    destroy -t ${topology} --cleanup


*** Variables ***
${lab-name}         crbfs-reload
${topology}         ${CURDIR}/05-reload.clab.yml
${lab-dir}          ${CURDIR}/clab-${lab-name}
${runtime}          docker
${runtime-cli}      sudo ${runtime}


*** Test Cases ***
Nodes report healthy and ping each other
    FOR    ${node}    IN    r1    r2
        Wait Until Keyword Succeeds    300s    5s    Node Is Healthy    ${node}
    END
    Wait Until Keyword Succeeds    30s    2s    Ping Succeeds    r1    192.0.2.2

Reload applies the edited startup config without a reboot
    ${started} =    Started At    r1
    Edit Startup Config    r1    before-reload    after-reload
    ${output} =    Clab Command    exec -t ${topology} --label clab-node-name=r1 --cmd 'clab-startup-config.sh --reload'
    Should Contain    ${output}    reloaded /var/config/clab/startup.cfg
    ${config} =    RBFS CLI    r1    show config set
    Should Contain    ${config}    description after-reload
    Should Not Contain    ${config}    before-reload
    ${now} =    Started At    r1
    Should Be Equal    ${started}    ${now}
    Ping Succeeds    r1    192.0.2.2

Reload removes lines removed from the file
    Edit Startup Config    r1    set interface hostif-0/0/1 unit 0 address ipv4 192.0.2.1/24    ${EMPTY}
    Clab Command    exec -t ${topology} --label clab-node-name=r1 --cmd 'clab-startup-config.sh --reload'
    ${config} =    RBFS CLI    r1    show config set
    Should Not Contain    ${config}    192.0.2.1/24
    Should Contain    ${config}    set interface hostif-0/0/1 host-if eth1

A reload of a broken file leaves the running config untouched
    ${before} =    RBFS CLI    r1    show config set
    Edit Startup Config    r1    description after-reload    descriptoin typo
    ${output} =    Clab Command    exec -t ${topology} --label clab-node-name=r1 --cmd 'clab-startup-config.sh --reload'    expect_rc=any
    Should Contain    ${output}    CLI syntax error
    Should Not Contain    ${output}    reloaded /var/config/clab/startup.cfg
    ${after} =    RBFS CLI    r1    show config set
    Should Be Equal    ${before}    ${after}
    Node Is Healthy    r1


*** Keywords ***
Clab Command
    [Arguments]    ${args}    ${expect_rc}=0
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${CLAB_BIN} --runtime ${runtime} ${args} 2>&1
    Log    ${output}
    IF    '${expect_rc}' != 'any'
        Should Be Equal As Integers    ${rc}    ${expect_rc}
    END
    RETURN    ${output}

Edit Startup Config
    [Documentation]    Replaces text in the node's startup config in the lab directory.
    [Arguments]    ${node}    ${old}    ${new}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    sudo sed -i 's|${old}|${new}|' ${lab-dir}/${node}/config/startup.cfg
    Should Be Equal As Integers    ${rc}    0
    Log File    ${lab-dir}/${node}/config/startup.cfg

Started At
    [Arguments]    ${node}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '{{.State.StartedAt}}' clab-${lab-name}-${node}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}

Node Is Healthy
    [Arguments]    ${node}
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} inspect -f '{{.State.Health.Status}}' clab-${lab-name}-${node}
    Should Be Equal    ${output}    healthy

Ping Succeeds
    [Arguments]    ${node}    ${address}
    ${output} =    RBFS CLI    ${node}    ping ${address} count 3
    Should Match Regexp    ${output}    \\b[1-9]\\d* received

RBFS CLI
    [Documentation]    Runs one RBFS CLI command as supervisor. The CLI does not
    ...    run as root and needs SSH_SESSION_ID, which an SSH login sets.
    [Arguments]    ${node}    ${command}    ${mode}=-n -1
    ${rc}    ${output} =    Run And Return Rc And Output
    ...    ${runtime-cli} exec clab-${lab-name}-${node} runuser -u supervisor -- env -C /home/supervisor HOME=/home/supervisor USER=supervisor SSH_SESSION_ID=clab-test cli ${mode} ${command} </dev/null 2>&1
    Log    ${output}
    Should Be Equal As Integers    ${rc}    0
    RETURN    ${output}
