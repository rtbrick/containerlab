*** Settings ***
Library     OperatingSystem


*** Keywords ***
Skip Without Image
    [Documentation]    Skips the suite when the cRBFS image, CRBFS_IMAGE or the kind's
    ...    default, is not on the host.
    ${image} =    Get Environment Variable    CRBFS_IMAGE
    ...    artifacts.rtbrick.com/rtbrick-containerlabs/crbfs:latest
    ${rc} =    Run And Return Rc    ${runtime-cli} image inspect ${image} >/dev/null 2>&1
    IF    ${rc} != 0
        Skip    The image ${image} is not on this host, pull it to run this suite.
    END
