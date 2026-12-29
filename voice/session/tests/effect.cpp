// SPDX-License-Identifier: MIT
#include <cstdio>
extern "C" int __stdcall LabPipelineTest();
int main() {
    const auto result = LabPipelineTest();
    std::printf("Offline COM pipeline result %d\n", result);
    return result;
}
