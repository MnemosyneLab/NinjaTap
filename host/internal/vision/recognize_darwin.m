//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#include <string.h>
#include "_cgo_export.h"

void *newTextRequest(void) {
    @autoreleasepool {
        VNRecognizeTextRequest *request = [VNRecognizeTextRequest new];
        request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        // With English first, Vision can misread Chinese labels as Latin text.
        request.recognitionLanguages = @[@"zh-Hans", @"en-US"];
        request.usesLanguageCorrection = YES;
        return request;
    }
}

void cancelTextRequest(void *request) {
    @autoreleasepool {
        [(VNRecognizeTextRequest *)request cancel];
    }
}

void releaseTextRequest(void *request) {
    @autoreleasepool {
        [(VNRecognizeTextRequest *)request release];
    }
}

char *runTextRequest(void *ptr, const void *data, size_t size, uintptr_t handle) {
    @autoreleasepool {
        @try {
            VNRecognizeTextRequest *request = ptr;
            NSData *image = [NSData dataWithBytes:data length:size];
            VNImageRequestHandler *handler =
                [[[VNImageRequestHandler alloc] initWithData:image options:@{}] autorelease];
            NSError *error = nil;
            if (![handler performRequests:@[request] error:&error]) {
                return strdup(error.localizedDescription.UTF8String ?: "Vision request failed");
            }
            for (VNRecognizedTextObservation *obs in request.results) {
                VNRecognizedText *candidate = [obs topCandidates:1].firstObject;
                if (candidate.confidence < 0.3f) continue;
                CGRect box = obs.boundingBox;
                NSString *text = candidate.string;
                ninjatapTextHit(handle, (char *)text.UTF8String,
                               (int)[text lengthOfBytesUsingEncoding:NSUTF8StringEncoding],
                               box.origin.x, box.origin.y, box.size.width, box.size.height,
                               candidate.confidence);
            }
            return NULL;
        } @catch (NSException *exception) {
            return strdup(exception.reason.UTF8String ?: "Vision exception");
        }
    }
}
