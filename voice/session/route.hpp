// SPDX-License-Identifier: MIT
#pragma once
namespace ma {
// Empty means dry passthrough. No dispatch based on a device name or array position alone.
template<typename T>
bool captureRoute(bool discovery,bool confirmedCapture,const T& empty,
                  const T& endpoint,const T& initialization){
 return !discovery&&confirmedCapture&&endpoint!=empty&&
        (initialization==empty||initialization==endpoint);
}
}
